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
		Classifier: classifier.NewForConfigWithPaths(cfg.Classifier, paths),
		Now:        time.Now,
	}
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

// Pick executes the full decision pipeline:
// Classify -> Gather Cached Catalogs & SWR/Fresh Quota -> Filter/Validate -> Pace -> Optional Reserve -> Explain.
func (e *Engine) Pick(ctx context.Context, req PickRequest) (*PickResult, error) {
	if e.Config == nil {
		return nil, errors.New("engine config is nil")
	}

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
	clsRes, err := cls.Classify(ctx, classifier.ClassifyRequest{
		Prompt:       req.Prompt,
		ExplicitLane: req.ExplicitLane,
		ExplicitTags: req.ExplicitTags,
	}, e.Config.Lanes, e.Config.DefaultLane)
	if err != nil {
		return nil, err
	}

	lane, ok := e.Config.FindLane(clsRes.LaneID)
	if !ok {
		return nil, fmt.Errorf("%w: %q", classifier.ErrUnknownLane, clsRes.LaneID)
	}

	// 2. Collect cached catalogs and quota snapshots for harnesses referenced by this lane.
	warnings := append([]string{}, req.ExtraWarnings...)
	catalogs := make(map[string][]harness.ModelSpec)
	snapshots := make(map[poolKey]harness.PoolSnapshot)

	neededHarnesses := uniqueHarnessesInLane(lane)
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

		if catCache, cErr := harness.LoadModelCatalog(e.Paths, hID); cErr == nil && catCache != nil && len(catCache.Models) > 0 {
			catalogs[hID] = catCache.Models
		}

		adapter, hasAdapter := e.getAdapter(hID)
		if !hasAdapter {
			continue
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

	// 3. Select candidate & optionally reserve atomically under inflight.lock.
	var result *PickResult
	if req.Reserve && e.Inflight != nil {
		err = e.Inflight.WithLock(func(tx *store.InflightTx) error {
			active := tx.Active()
			res, selErr := e.selectCandidate(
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
			if selErr != nil {
				return selErr
			}

			ttl := req.TTL
			if ttl <= 0 {
				ttl = lane.EffectiveReserveTTL()
			}
			reservation, addErr := tx.Add(res.Harness, res.QuotaPool, ttl)
			if addErr != nil {
				return addErr
			}
			res.Reserved = true
			res.ReservationID = reservation.ID
			result = res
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

	return e.selectCandidate(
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
	catalogs := make(map[string][]harness.ModelSpec)
	for _, hID := range uniqueHarnessesInLane(lane) {
		if catCache, cErr := harness.LoadModelCatalog(e.Paths, hID); cErr == nil && catCache != nil && len(catCache.Models) > 0 {
			catalogs[hID] = catCache.Models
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
		nil,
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
	now := e.now()
	skipped := make([]SkippedCandidate, 0)
	warnings := make([]string, 0, len(baseWarnings)+1)
	warnings = append(warnings, baseWarnings...)
	if strings.TrimSpace(clsRes.FallbackReason) != "" {
		warnings = append(warnings, formatClassifierFallbackWarning(cfg.Classifier, clsRes.FallbackReason))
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
			return nil, fmt.Errorf("%w: no enabled, unexcluded, catalog-valid fallback remains in lane %q", ErrNoEligibleFallback, lane.ID)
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

	return &PickResult{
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
		Warnings:                 dedupeStrings(warnings),
	}, nil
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
