package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/classifier"
	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/quota"
	"github.com/crathgeb/model-buddy/internal/store"
	"github.com/crathgeb/model-buddy/internal/sysone"
)

var (
	// ErrNoEligibleFallback indicates zero candidates remained after enabled, filter, and drift checks (CLI exit 3).
	ErrNoEligibleFallback = errors.New("no_eligible_fallback")
	// ErrUnknownHarness indicates a caller --harness filter referenced an unknown harness ID (CLI exit 2).
	ErrUnknownHarness = errors.New("unknown harness")
)

// PickRequest holds all parameters for a routing decision.
type PickRequest struct {
	Prompt        string
	ExplicitLane  string
	ExplicitTags  []string
	HarnessFilter []string
	ExcludeFilter []string
	Critical      bool
	Reserve       bool
	TTL           time.Duration
	Fresh         bool
	ExtraWarnings []string
}

// SkippedCandidate records a lane fallback that was skipped during evaluation.
type SkippedCandidate struct {
	Rank      int    `json:"rank"`
	Harness   string `json:"harness"`
	Model     string `json:"model"`
	Effort    string `json:"effort"`
	QuotaPool string `json:"quota_pool"`
	Reason    string `json:"reason"`
}

// FallbackSummary describes an unchosen subsequent fallback candidate.
type FallbackSummary struct {
	Harness   string `json:"harness"`
	Model     string `json:"model"`
	Effort    string `json:"effort"`
	QuotaPool string `json:"quota_pool"`
}

// PickResult is the structured JSON output of engine.Pick() and `model-buddy pick --json`.
type PickResult struct {
	Harness                  string             `json:"harness"`
	Model                    string             `json:"model"`
	Effort                   string             `json:"effort"`
	QuotaPool                string             `json:"quota_pool"`
	Lane                     string             `json:"lane"`
	MatchedTags              []string           `json:"matched_tags"`
	Classifier               string             `json:"classifier"`
	ClassifierFallbackReason string             `json:"classifier_fallback_reason"`
	Critical                 bool               `json:"critical"`
	ForcedFallback           bool               `json:"forced_fallback"`
	Reserved                 bool               `json:"reserved"`
	ReservationID            string             `json:"reservation_id,omitempty"`
	CLIFlags                 []string           `json:"cli_flags"`
	Command                  []string           `json:"command"`
	Reason                   string             `json:"reason"`
	Skipped                  []SkippedCandidate `json:"skipped"`
	Fallbacks                []FallbackSummary  `json:"fallbacks"`
	Warnings                 []string           `json:"warnings"`
}

// SimulatedPool overrides a pool's quota values for in-memory Simulate() runs.
type SimulatedPool struct {
	Used     float64 `json:"used"`
	DaysLeft float64 `json:"days_left"`
	Burst5h  float64 `json:"burst_5h"`
}

// SimulateRequest runs an in-memory decision with zero disk side effects.
type SimulateRequest struct {
	Prompt        string                   `json:"prompt"`
	ExplicitLane  string                   `json:"lane,omitempty"`
	ExplicitTags  []string                 `json:"tags,omitempty"`
	HarnessFilter []string                 `json:"harness_filter,omitempty"`
	ExcludeFilter []string                 `json:"exclude_filter,omitempty"`
	Critical      bool                     `json:"critical"`
	Policy        string                   `json:"policy,omitempty"`
	Classifier    string                   `json:"classifier,omitempty"`
	Lanes         []config.Lane            `json:"lanes,omitempty"`
	Enabled       map[string]bool          `json:"enabled,omitempty"`
	Pools         map[string]SimulatedPool `json:"pools,omitempty"`
}

// Engine executes routing, quota pacing, and optional in-flight reservations.
type Engine struct {
	Config     *config.Config
	Paths      store.Paths
	Registry   *harness.Registry
	Inflight   *store.InflightStore
	Audit      *store.AuditStore
	Classifier classifier.Classifier
	Now        func() time.Time
}

// New constructs an Engine from config, paths, registry, and inflight store.
func New(cfg *config.Config, paths store.Paths, reg *harness.Registry, inflight *store.InflightStore) *Engine {
	return &Engine{
		Config:     cfg,
		Paths:      paths,
		Registry:   reg,
		Inflight:   inflight,
		Audit:      store.NewAuditStore(paths),
		Classifier: classifier.NewForConfigWithPaths(cfg.Classifier, paths),
		Now:        time.Now,
	}
}

func (e *Engine) auditStore() *store.AuditStore {
	if e.Audit != nil {
		return e.Audit
	}
	if e.Paths.StateDir != "" {
		return store.NewAuditStore(e.Paths)
	}
	return nil
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

// Pick executes the full decision pipeline:
// Classify -> Gather Cached Catalogs & SWR/Fresh Quota -> Filter/Validate -> Pace -> Optional Reserve -> Explain.
func (e *Engine) Pick(ctx context.Context, req PickRequest) (result *PickResult, err error) {
	if e.Config == nil {
		return nil, errors.New("engine config is nil")
	}

	startWall := time.Now()
	var (
		lane    config.Lane
		hasLane bool
		clsRes  classifier.ClassifyResult
		hasCls  bool
		outcome *selectOutcome
	)
	defer func() {
		e.recordPickAudit(req, startWall, lane, hasLane, clsRes, hasCls, outcome, result, err)
	}()

	// Validate --harness filter IDs up front (exit 2 on unknown harness).
	allowHarness, err := e.buildHarnessAllowlist(req.HarnessFilter)
	if err != nil {
		return nil, err
	}
	excludeHarness, excludeModel := parseExcludeFilters(req.ExcludeFilter)

	// 1. Classify task -> lane.
	cls := e.Classifier
	if cls == nil {
		cls = classifier.NewForConfigWithPaths(e.Config.Classifier, e.Paths)
	}
	clsRes, err = cls.Classify(ctx, classifier.ClassifyRequest{
		Prompt:       req.Prompt,
		ExplicitLane: req.ExplicitLane,
		ExplicitTags: req.ExplicitTags,
	}, e.Config.Lanes, e.Config.DefaultLane)
	if err != nil {
		return nil, err
	}
	hasCls = true

	var ok bool
	lane, ok = e.Config.FindLane(clsRes.LaneID)
	if !ok {
		return nil, fmt.Errorf("%w: %q", classifier.ErrUnknownLane, clsRes.LaneID)
	}
	hasLane = true

	// 2. Collect cached catalogs and quota snapshots for harnesses referenced by this lane.
	warnings := append([]string{}, req.ExtraWarnings...)
	catalogs := make(map[string][]harness.ModelSpec)
	snapshots := make(map[poolKey]harness.PoolSnapshot)

	neededHarnesses := uniqueHarnessesInLane(lane)
	starter := len(lane.Fallbacks) == 0
	if starter {
		neededHarnesses = EnabledHarnesses(e.Config, e.Registry)
	}
	starterCatalogs := make(map[string]harness.Catalog)
	fetchMode := harness.QuotaModeSWR
	if req.Fresh {
		fetchMode = harness.QuotaModeFresh
	}

	for _, hID := range neededHarnesses {
		if !e.Config.HarnessEnabled(hID) {
			continue
		}
		if len(allowHarness) > 0 && !allowHarness[hID] {
			continue
		}
		if excludeHarness[hID] {
			continue
		}

		adapter, hasAdapter := e.getAdapter(hID)
		if !hasAdapter {
			continue
		}
		cat := harness.ResolveCatalog(ctx, e.Paths, adapter, harness.CatalogSWR, e.now())
		warnings = append(warnings, cat.Warnings...)
		starterCatalogs[hID] = cat
		// Only a complete catalog can prove that a configured model is missing.
		if cat.Complete {
			catalogs[hID] = cat.Models
		}
		if swrAdapter, ok := adapter.(harness.SWRQuotaAdapter); ok {
			qRes, qErr := swrAdapter.FetchQuotaWithMode(ctx, fetchMode)
			if qErr != nil {
				warnings = append(warnings, fmt.Sprintf("%s quota fetch error: %v", hID, qErr))
			} else {
				warnings = append(warnings, qRes.Warnings...)
				for _, snap := range qRes.Snapshots {
					snapshots[poolKey{harness: hID, pool: snap.PoolID}] = snap
				}
			}
		} else {
			snaps, qErr := adapter.FetchQuota(ctx)
			if qErr != nil {
				warnings = append(warnings, fmt.Sprintf("%s quota fetch error: %v", hID, qErr))
			} else {
				for _, snap := range snaps {
					snapshots[poolKey{harness: hID, pool: snap.PoolID}] = snap
				}
			}
		}
	}

	if starter {
		lane.Fallbacks = StarterFallbacks(lane.ID, neededHarnesses, starterCatalogs)
		if len(lane.Fallbacks) > 0 {
			warnings = append(warnings, StarterWarning(lane.ID))
		}
	}

	// 3. Select candidate & optionally reserve atomically under inflight.lock.
	if req.Reserve && e.Inflight != nil {
		err = e.Inflight.WithLock(func(tx *store.InflightTx) error {
			active := tx.Active()
			out, selErr := e.selectCandidateInternal(
				e.Config,
				lane,
				clsRes,
				req.Critical,
				allowHarness,
				excludeHarness,
				excludeModel,
				catalogs,
				snapshots,
				active,
				warnings,
			)
			outcome = out
			if selErr != nil {
				return selErr
			}

			ttl := req.TTL
			if ttl <= 0 {
				ttl = lane.EffectiveReserveTTL()
			}
			reservation, addErr := tx.Add(out.result.Harness, out.result.QuotaPool, ttl)
			if addErr != nil {
				return addErr
			}
			out.result.Reserved = true
			out.result.ReservationID = reservation.ID
			result = out.result
			return nil
		})
		if err != nil {
			return nil, err
		}
		return result, nil
	}

	var active []store.Reservation
	if e.Inflight != nil {
		active, _ = e.Inflight.Active()
	}

	outcome, err = e.selectCandidateInternal(
		e.Config,
		lane,
		clsRes,
		req.Critical,
		allowHarness,
		excludeHarness,
		excludeModel,
		catalogs,
		snapshots,
		active,
		warnings,
	)
	if err != nil {
		return nil, err
	}
	return outcome.result, nil
}

// Simulate runs the decision pipeline purely in memory using synthetic pool states,
// never reading or mutating inflight.json or invoking external CLIs.
func (e *Engine) Simulate(ctx context.Context, req SimulateRequest) (*PickResult, error) {
	simCfg := cloneConfig(e.Config)
	if req.Policy != "" {
		simCfg.QuotaPolicy = req.Policy
	}
	if req.Classifier != "" {
		simCfg.Classifier.Mode = req.Classifier
	}
	if len(req.Lanes) > 0 {
		simCfg.Lanes = req.Lanes
	}
	for hID, enabled := range req.Enabled {
		hc := simCfg.Harnesses[hID]
		hc.Enabled = enabled
		simCfg.Harnesses[hID] = hc
	}
	if err := simCfg.ValidateAndNormalize(); err != nil {
		return nil, err
	}

	allowHarness, err := e.buildHarnessAllowlist(req.HarnessFilter)
	if err != nil {
		return nil, err
	}
	excludeHarness, excludeModel := parseExcludeFilters(req.ExcludeFilter)

	cls := classifier.NewForConfigWithPaths(simCfg.Classifier, e.Paths)
	clsRes, err := cls.Classify(ctx, classifier.ClassifyRequest{
		Prompt:       req.Prompt,
		ExplicitLane: req.ExplicitLane,
		ExplicitTags: req.ExplicitTags,
	}, simCfg.Lanes, simCfg.DefaultLane)
	if err != nil {
		return nil, err
	}

	lane, ok := simCfg.FindLane(clsRes.LaneID)
	if !ok {
		return nil, fmt.Errorf("%w: %q", classifier.ErrUnknownLane, clsRes.LaneID)
	}

	now := e.now()
	simHarnesses := uniqueHarnessesInLane(lane)
	starter := len(lane.Fallbacks) == 0
	if starter {
		simHarnesses = EnabledHarnesses(simCfg, e.Registry)
	}
	catalogs := make(map[string][]harness.ModelSpec)
	starterCatalogs := make(map[string]harness.Catalog)
	for _, hID := range simHarnesses {
		adapter, ok := e.getAdapter(hID)
		if !ok {
			continue
		}
		cat := harness.ResolveCatalog(ctx, e.Paths, adapter, harness.CatalogCached, now)
		starterCatalogs[hID] = cat
		if cat.Complete {
			catalogs[hID] = cat.Models
		}
	}
	var warnings []string
	if starter {
		lane.Fallbacks = StarterFallbacks(lane.ID, simHarnesses, starterCatalogs)
		if len(lane.Fallbacks) > 0 {
			warnings = append(warnings, StarterWarning(lane.ID))
		}
	}

	snapshots := make(map[poolKey]harness.PoolSnapshot)
	for poolID, sp := range req.Pools {
		hID := inferHarnessForSimulatedPool(poolID)
		resetAt := now.Add(time.Duration(sp.DaysLeft * float64(24*time.Hour)))
		snapshots[poolKey{harness: hID, pool: poolID}] = harness.PoolSnapshot{
			HarnessID:     hID,
			PoolID:        poolID,
			PoolLabel:     poolID,
			WeeklyUsedPct: sp.Used,
			WeeklyResetAt: &resetAt,
			Burst5hPct:    sp.Burst5h,
			FetchedAt:     now,
			Source:        "simulated",
			Stale:         false,
		}
	}

	return e.selectCandidate(
		simCfg,
		lane,
		clsRes,
		req.Critical,
		allowHarness,
		excludeHarness,
		excludeModel,
		catalogs,
		snapshots,
		nil,
		warnings,
	)
}

type poolKey struct {
	harness string
	pool    string
}

type candidateChoice struct {
	index     int
	rank      int
	fb        config.Fallback
	poolID    string
	poolState quota.PoolState
}

type selectOutcome struct {
	result     *PickResult
	chosenPool *quota.PoolState
	skipped    []SkippedCandidate
	warnings   []string
}

func (e *Engine) selectCandidate(
	cfg *config.Config,
	lane config.Lane,
	clsRes classifier.ClassifyResult,
	critical bool,
	allowHarness map[string]bool,
	excludeHarness map[string]bool,
	excludeModel map[string]bool,
	catalogs map[string][]harness.ModelSpec,
	snapshots map[poolKey]harness.PoolSnapshot,
	activeReservations []store.Reservation,
	baseWarnings []string,
) (*PickResult, error) {
	out, err := e.selectCandidateInternal(
		cfg,
		lane,
		clsRes,
		critical,
		allowHarness,
		excludeHarness,
		excludeModel,
		catalogs,
		snapshots,
		activeReservations,
		baseWarnings,
	)
	if err != nil {
		return nil, err
	}
	return out.result, nil
}

func (e *Engine) selectCandidateInternal(
	cfg *config.Config,
	lane config.Lane,
	clsRes classifier.ClassifyResult,
	critical bool,
	allowHarness map[string]bool,
	excludeHarness map[string]bool,
	excludeModel map[string]bool,
	catalogs map[string][]harness.ModelSpec,
	snapshots map[poolKey]harness.PoolSnapshot,
	activeReservations []store.Reservation,
	baseWarnings []string,
) (*selectOutcome, error) {
	now := e.now()
	skipped := make([]SkippedCandidate, 0)
	warnings := make([]string, 0, len(baseWarnings)+1)
	warnings = append(warnings, baseWarnings...)
	warnings = append(warnings, clsRes.Warnings...)
	if strings.TrimSpace(clsRes.FallbackReason) != "" {
		warnings = append(warnings, formatClassifierFallbackWarning(cfg.Classifier, clsRes.FallbackReason))
	}

	if len(lane.Fallbacks) == 0 {
		return &selectOutcome{
			skipped:  skipped,
			warnings: dedupeStrings(warnings),
		}, emptyLaneError(lane.ID, len(allowHarness)+len(excludeHarness) > 0)
	}

	var firstEligible *candidateChoice
	var chosen *candidateChoice

	for i, fb := range lane.Fallbacks {
		rank := i + 1
		cat := catalogs[fb.Harness]
		poolID := harness.ResolvePoolForModel(fb.Harness, fb.Model, cat)

		// 1. Harness enabled check.
		if !cfg.HarnessEnabled(fb.Harness) {
			skipped = append(skipped, SkippedCandidate{
				Rank:      rank,
				Harness:   fb.Harness,
				Model:     fb.Model,
				Effort:    fb.Effort,
				QuotaPool: poolID,
				Reason:    "harness is disabled",
			})
			continue
		}

		// 2. Caller-side constraints (--harness, --exclude).
		if len(allowHarness) > 0 && !allowHarness[fb.Harness] {
			skipped = append(skipped, SkippedCandidate{
				Rank:      rank,
				Harness:   fb.Harness,
				Model:     fb.Model,
				Effort:    fb.Effort,
				QuotaPool: poolID,
				Reason:    "excluded by --harness filter",
			})
			continue
		}
		if excludeHarness[fb.Harness] || excludeModel[fb.Harness+":"+fb.Model] {
			skipped = append(skipped, SkippedCandidate{
				Rank:      rank,
				Harness:   fb.Harness,
				Model:     fb.Model,
				Effort:    fb.Effort,
				QuotaPool: poolID,
				Reason:    "excluded by --exclude filter",
			})
			continue
		}

		// 3. Live-catalog model drift validation (§4.4).
		// Only enforced when a non-empty cached discovered catalog exists; fails open otherwise.
		if len(cat) > 0 && !harness.CatalogHasModel(cat, cfg.ExtraModelsFor(fb.Harness), fb.Model) {
			reason := fmt.Sprintf("model %q not in discovered %s catalog or extra_models", fb.Model, fb.Harness)
			skipped = append(skipped, SkippedCandidate{
				Rank:      rank,
				Harness:   fb.Harness,
				Model:     fb.Model,
				Effort:    fb.Effort,
				QuotaPool: poolID,
				Reason:    reason,
			})
			warnings = append(warnings, fmt.Sprintf("lane %q fallback #%d references missing %s model %q (not in discovered catalog or extra_models)", lane.ID, rank, fb.Harness, fb.Model))
			continue
		}

		// Candidate is eligible. Evaluate quota pacing (Check 4).
		snap, ok := snapshots[poolKey{harness: fb.Harness, pool: poolID}]
		if !ok {
			snap = harness.PoolSnapshot{
				HarnessID: fb.Harness,
				PoolID:    poolID,
				PoolLabel: poolID,
				Source:    "none",
				Stale:     true,
			}
		}
		pState := quota.Evaluate(snap, now, activeReservations)

		cand := &candidateChoice{
			index:     i,
			rank:      rank,
			fb:        fb,
			poolID:    poolID,
			poolState: pState,
		}
		if firstEligible == nil {
			firstEligible = cand
		}

		shouldSkip, skipReason := quota.ShouldSkip(pState, cfg.QuotaPolicy, critical)
		if shouldSkip {
			skipped = append(skipped, SkippedCandidate{
				Rank:      rank,
				Harness:   fb.Harness,
				Model:     fb.Model,
				Effort:    fb.Effort,
				QuotaPool: poolID,
				Reason:    skipReason,
			})
			continue
		}

		chosen = cand
		break
	}

	forcedFallback := false
	if chosen == nil {
		if firstEligible == nil {
			return &selectOutcome{
				skipped:  skipped,
				warnings: dedupeStrings(warnings),
			}, fmt.Errorf("%w: no enabled, unexcluded, catalog-valid fallback remains in lane %q", ErrNoEligibleFallback, lane.ID)
		}
		chosen = firstEligible
		forcedFallback = true
	}

	// Build remaining fallbacks list (eligible candidates after chosen index).
	fallbacks := make([]FallbackSummary, 0)
	for j := chosen.index + 1; j < len(lane.Fallbacks); j++ {
		fb := lane.Fallbacks[j]
		if !cfg.HarnessEnabled(fb.Harness) {
			continue
		}
		if len(allowHarness) > 0 && !allowHarness[fb.Harness] {
			continue
		}
		if excludeHarness[fb.Harness] || excludeModel[fb.Harness+":"+fb.Model] {
			continue
		}
		cat := catalogs[fb.Harness]
		if len(cat) > 0 && !harness.CatalogHasModel(cat, cfg.ExtraModelsFor(fb.Harness), fb.Model) {
			continue
		}
		fallbacks = append(fallbacks, FallbackSummary{
			Harness:   fb.Harness,
			Model:     fb.Model,
			Effort:    fb.Effort,
			QuotaPool: harness.ResolvePoolForModel(fb.Harness, fb.Model, cat),
		})
	}

	// Format CLI flags & full command argv.
	cliFlags, command := e.formatCommand(chosen.fb.Harness, chosen.fb.Model, chosen.fb.Effort, catalogs[chosen.fb.Harness])

	// Build human-readable reason.
	reason := e.buildReason(chosen, forcedFallback, critical, skipped, catalogs)

	matchedTags := clsRes.MatchedTags
	if matchedTags == nil {
		matchedTags = []string{}
	}

	dedupedWarnings := dedupeStrings(warnings)
	res := &PickResult{
		Harness:                  chosen.fb.Harness,
		Model:                    chosen.fb.Model,
		Effort:                   chosen.fb.Effort,
		QuotaPool:                chosen.poolID,
		Lane:                     lane.ID,
		MatchedTags:              matchedTags,
		Classifier:               clsRes.ClassifierUsed,
		ClassifierFallbackReason: clsRes.FallbackReason,
		Critical:                 critical,
		ForcedFallback:           forcedFallback,
		Reserved:                 false,
		CLIFlags:                 cliFlags,
		Command:                  command,
		Reason:                   reason,
		Skipped:                  skipped,
		Fallbacks:                fallbacks,
		Warnings:                 dedupedWarnings,
	}
	poolCopy := chosen.poolState
	return &selectOutcome{
		result:     res,
		chosenPool: &poolCopy,
		skipped:    skipped,
		warnings:   dedupedWarnings,
	}, nil
}

func (e *Engine) recordPickAudit(
	req PickRequest,
	startWall time.Time,
	lane config.Lane,
	hasLane bool,
	clsRes classifier.ClassifyResult,
	hasCls bool,
	outcome *selectOutcome,
	res *PickResult,
	pickErr error,
) {
	st := e.auditStore()
	if st == nil {
		return
	}

	entry := store.AuditEntry{
		Timestamp:     e.now(),
		DurationMS:    time.Since(startWall).Milliseconds(),
		Prompt:        req.Prompt,
		ExplicitLane:  req.ExplicitLane,
		ExplicitTags:  append([]string(nil), req.ExplicitTags...),
		HarnessFilter: append([]string(nil), req.HarnessFilter...),
		ExcludeFilter: append([]string(nil), req.ExcludeFilter...),
		Critical:      req.Critical,
		Reserve:       req.Reserve,
		Fresh:         req.Fresh,
		QuotaPolicy:   e.Config.QuotaPolicy,
	}

	if hasCls {
		entry.Lane = clsRes.LaneID
		entry.Classifier = clsRes.ClassifierUsed
		entry.ClassifierFallbackReason = clsRes.FallbackReason
		entry.MatchedTags = append([]string(nil), clsRes.MatchedTags...)
	}
	if hasLane {
		entry.Lane = lane.ID
		entry.LaneName = lane.Name
	}

	if res != nil {
		entry.Lane = res.Lane
		entry.Classifier = res.Classifier
		entry.ClassifierFallbackReason = res.ClassifierFallbackReason
		entry.MatchedTags = append([]string(nil), res.MatchedTags...)
		entry.Harness = res.Harness
		entry.Model = res.Model
		entry.Effort = res.Effort
		entry.QuotaPool = res.QuotaPool
		entry.ForcedFallback = res.ForcedFallback
		entry.Reserved = res.Reserved
		entry.ReservationID = res.ReservationID
		entry.CLIFlags = append([]string(nil), res.CLIFlags...)
		entry.Command = append([]string(nil), res.Command...)
		entry.Reason = res.Reason
		entry.Skipped = toAuditSkipped(res.Skipped)
		entry.Warnings = append([]string(nil), res.Warnings...)
	} else if outcome != nil {
		entry.Skipped = toAuditSkipped(outcome.skipped)
		entry.Warnings = append([]string(nil), outcome.warnings...)
	}

	if outcome != nil && outcome.chosenPool != nil {
		ps := outcome.chosenPool
		entry.PoolSnapshot = &store.AuditPoolSnapshot{
			PoolID:           ps.PoolID,
			PoolLabel:        ps.PoolLabel,
			WeeklyUsedPct:    ps.WeeklyUsedPct,
			EffectiveWeekly:  ps.EffectiveWeekly,
			Burst5hPct:       ps.Burst5hPct,
			EffectiveBurst5h: ps.EffectiveBurst5h,
			DaysLeft:         ps.DaysLeft,
			Pace:             ps.Pace,
			Level:            ps.Level,
			Label:            ps.Label,
			InFlightCount:    ps.InFlightCount,
			Source:           ps.Source,
			Stale:            ps.Stale,
		}
	}

	if pickErr != nil {
		entry.Error = pickErr.Error()
	}

	// Fail-open: audit write errors must never break engine.Pick().
	_, _ = st.Append(entry)
}

func toAuditSkipped(in []SkippedCandidate) []store.AuditSkippedCandidate {
	out := make([]store.AuditSkippedCandidate, len(in))
	for i, s := range in {
		out[i] = store.AuditSkippedCandidate{
			Rank:      s.Rank,
			Harness:   s.Harness,
			Model:     s.Model,
			Effort:    s.Effort,
			QuotaPool: s.QuotaPool,
			Reason:    s.Reason,
		}
	}
	return out
}

func (e *Engine) formatCommand(harnessID, model, effort string, catalog []harness.ModelSpec) ([]string, []string) {
	if adapter, ok := e.getAdapter(harnessID); ok {
		flags := adapter.FormatCLIArgs(model, effort, catalog)
		if flags == nil {
			flags = []string{}
		}
		cmd := make([]string, 0, 1+len(flags))
		cmd = append(cmd, adapter.Binary())
		cmd = append(cmd, flags...)
		return flags, cmd
	}
	flags := []string{"--model", model}
	if effort != "" {
		flags = append(flags, "--effort", effort)
	}
	cmd := append([]string{harnessID}, flags...)
	return flags, cmd
}

func (e *Engine) buildReason(
	chosen *candidateChoice,
	forcedFallback bool,
	critical bool,
	skipped []SkippedCandidate,
	catalogs map[string][]harness.ModelSpec,
) string {
	chosenHarnessName := e.harnessDisplayName(chosen.fb.Harness)
	chosenModelLabel := harness.LookupModelLabel(catalogs[chosen.fb.Harness], chosen.fb.Model)

	if forcedFallback {
		return fmt.Sprintf("Forced fallback to #%d (%s · %s) because all eligible quota pools are under pressure.", chosen.rank, chosenHarnessName, chosenModelLabel)
	}
	if len(skipped) > 0 {
		first := skipped[0]
		skipHarnessName := e.harnessDisplayName(first.Harness)
		skipModelLabel := harness.LookupModelLabel(catalogs[first.Harness], first.Model)
		return fmt.Sprintf("Stepped to fallback #%d because %s · %s was skipped: %s.", chosen.rank, skipHarnessName, skipModelLabel, first.Reason)
	}
	if critical && chosen.poolState.Level == quota.LevelReserve {
		return fmt.Sprintf("Selected primary choice %s · %s using Critical override on reserved quota headroom (%.0f%% used, %.1f days left).", chosenHarnessName, chosenModelLabel, chosen.poolState.EffectiveWeekly, chosen.poolState.DaysLeft)
	}
	if chosen.poolState.Level == quota.LevelExpiring {
		return fmt.Sprintf("Selected primary choice %s · %s (pool resets in %.1f days—use-it-or-lose-it).", chosenHarnessName, chosenModelLabel, chosen.poolState.DaysLeft)
	}
	return fmt.Sprintf("Selected primary choice %s · %s (%s).", chosenHarnessName, chosenModelLabel, chosen.poolState.Label)
}

func (e *Engine) harnessDisplayName(id string) string {
	if a, ok := e.getAdapter(id); ok {
		return a.DisplayName()
	}
	return id
}

func (e *Engine) getAdapter(id string) (harness.HarnessAdapter, bool) {
	if e.Registry == nil {
		return nil, false
	}
	return e.Registry.Get(id)
}

func (e *Engine) buildHarnessAllowlist(filters []string) (map[string]bool, error) {
	if len(filters) == 0 {
		return nil, nil
	}
	known := map[string]bool{}
	if e.Registry != nil {
		for _, id := range e.Registry.IDs() {
			known[id] = true
		}
	}
	for id := range e.Config.Harnesses {
		known[id] = true
	}

	allow := make(map[string]bool, len(filters))
	for _, raw := range filters {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if !known[id] {
			return nil, fmt.Errorf("%w: %q", ErrUnknownHarness, id)
		}
		allow[id] = true
	}
	return allow, nil
}

func parseExcludeFilters(filters []string) (map[string]bool, map[string]bool) {
	exHarness := map[string]bool{}
	exModel := map[string]bool{}
	for _, raw := range filters {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if idx := strings.IndexByte(item, ':'); idx > 0 {
			h := strings.TrimSpace(item[:idx])
			m := strings.TrimSpace(item[idx+1:])
			if h != "" && m != "" {
				exModel[h+":"+m] = true
			}
		} else {
			exHarness[item] = true
		}
	}
	return exHarness, exModel
}

// CheckCatalogDrift scans all configured lane fallbacks against non-empty cached
// discovered model catalogs and returns warnings for any missing/renamed models.
func CheckCatalogDrift(cfg *config.Config, catalogs map[string][]harness.ModelSpec) []string {
	var warnings []string
	for _, lane := range cfg.Lanes {
		for i, fb := range lane.Fallbacks {
			cat := catalogs[fb.Harness]
			if len(cat) == 0 {
				continue
			}
			if !harness.CatalogHasModel(cat, cfg.ExtraModelsFor(fb.Harness), fb.Model) {
				warnings = append(warnings, fmt.Sprintf("lane %q fallback #%d references missing %s model %q (not in discovered catalog or extra_models)", lane.ID, i+1, fb.Harness, fb.Model))
			}
		}
	}
	return warnings
}

func uniqueHarnessesInLane(lane config.Lane) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(lane.Fallbacks))
	for _, fb := range lane.Fallbacks {
		if !seen[fb.Harness] {
			seen[fb.Harness] = true
			out = append(out, fb.Harness)
		}
	}
	return out
}

func inferHarnessForSimulatedPool(poolID string) string {
	switch {
	case strings.HasPrefix(poolID, "claude"):
		return harness.ClaudeHarnessID
	case strings.HasPrefix(poolID, "agy"):
		return harness.AgyHarnessID
	case strings.HasPrefix(poolID, "codex"):
		return harness.CodexHarnessID
	default:
		if idx := strings.IndexByte(poolID, '-'); idx > 0 {
			return poolID[:idx]
		}
		return poolID
	}
}

func cloneConfig(src *config.Config) *config.Config {
	cp := *src
	cp.Harnesses = make(map[string]config.HarnessConfig, len(src.Harnesses))
	for k, v := range src.Harnesses {
		extras := make([]string, len(v.ExtraModels))
		copy(extras, v.ExtraModels)
		hCopy := v
		hCopy.ExtraModels = extras
		cp.Harnesses[k] = hCopy
	}
	cp.Lanes = make([]config.Lane, len(src.Lanes))
	for i, l := range src.Lanes {
		tags := make([]string, len(l.Tags))
		copy(tags, l.Tags)
		fbs := make([]config.Fallback, len(l.Fallbacks))
		copy(fbs, l.Fallbacks)
		l.Tags = tags
		l.Fallbacks = fbs
		cp.Lanes[i] = l
	}
	return &cp
}

func dedupeStrings(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func formatClassifierFallbackWarning(clsCfg config.ClassifierConfig, reason string) string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return ""
	}
	lower := strings.ToLower(reason)
	if strings.Contains(lower, "connection refused") {
		activeModel := strings.TrimSpace(clsCfg.SystemOne.ActiveModel)
		endpoint := strings.TrimSpace(clsCfg.SystemOne.Endpoint)
		entry, hasEntry := sysone.CatalogByID(activeModel)
		if endpoint == "" && hasEntry {
			endpoint = entry.DefaultEndpoint
		}
		isLocal := isLoopbackEndpoint(endpoint) ||
			(hasEntry && !entry.Hosted) ||
			strings.Contains(reason, "127.0.0.1") ||
			strings.Contains(lower, "localhost") ||
			strings.Contains(reason, "[::1]")
		if isLocal && activeModel != "" && (!hasEntry || !entry.Hosted) {
			return fmt.Sprintf("%s; run 'model-buddy setup system-one %s --start' to start the local server", reason, activeModel)
		}
	}
	return reason
}

func isLoopbackEndpoint(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	h := strings.Trim(strings.ToLower(strings.TrimSpace(u.Hostname())), "[]")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
