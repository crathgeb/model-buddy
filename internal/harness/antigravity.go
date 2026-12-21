package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
)

const (
	AgyHarnessID    = "antigravity"
	AgyGeminiPoolID = "agy-gemini"
	AgyClaudePoolID = "agy-claude"
	AgyFreshTTL     = 60 * time.Second
	AgySWRWindow    = 30 * time.Minute
	AgyCmdTimeout   = 10 * time.Second
	AgyUsageSource  = "agy-usage-json"
)

var (
	ansiCSIRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	ansiOSCRe = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
)

type effortSuffixSpec struct {
	idSuffix    string
	labelSuffix string
	effort      string
}

// Checked in order so -xhigh matches before -high.
var agyEffortSuffixes = []effortSuffixSpec{
	{idSuffix: "-xhigh", labelSuffix: "(XHigh)", effort: "xhigh"},
	{idSuffix: "-medium", labelSuffix: "(Medium)", effort: "medium"},
	{idSuffix: "-high", labelSuffix: "(High)", effort: "high"},
	{idSuffix: "-low", labelSuffix: "(Low)", effort: "low"},
	{idSuffix: "-max", labelSuffix: "(Max)", effort: "max"},
}

var canonicalEffortRank = map[string]int{
	"low":    0,
	"medium": 1,
	"high":   2,
	"xhigh":  3,
	"max":    4,
}

// AntigravityAdapter integrates the local `agy` CLI.
type AntigravityAdapter struct {
	Paths        store.Paths
	Inflight     *store.InflightStore
	ExtraModels  []string
	BinaryPath   string
	Now          func() time.Time
	ExecCmd      func(ctx context.Context, name string, args ...string) ([]byte, error)
	SpawnRefresh func(harnessID string) error
}

// NewAntigravityAdapter constructs an AntigravityAdapter with default executors.
func NewAntigravityAdapter(paths store.Paths, inflight *store.InflightStore) *AntigravityAdapter {
	return &AntigravityAdapter{
		Paths:        paths,
		Inflight:     inflight,
		BinaryPath:   "agy",
		Now:          time.Now,
		ExecCmd:      defaultExecCmd,
		SpawnRefresh: SpawnDetachedRefresh,
	}
}

func defaultExecCmd(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("%s %s failed: %w: %s", name, strings.Join(args, " "), err, errMsg)
		}
		return nil, fmt.Errorf("%s %s failed: %w", name, strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}

func (a *AntigravityAdapter) ID() string          { return AgyHarnessID }
func (a *AntigravityAdapter) DisplayName() string { return "Antigravity" }
func (a *AntigravityAdapter) Binary() string      { return "agy" }
func (a *AntigravityAdapter) SourceLabel() string { return "agy usage --json" }
func (a *AntigravityAdapter) DiscoveryCmd() string {
	return "agy models"
}

func (a *AntigravityAdapter) now() time.Time {
	if a.Now != nil {
		return a.Now().UTC()
	}
	return time.Now().UTC()
}

func (a *AntigravityAdapter) binaryPath() string {
	if a.BinaryPath != "" {
		return a.BinaryPath
	}
	return "agy"
}

func (a *AntigravityAdapter) runCmd(ctx context.Context, args ...string) ([]byte, error) {
	runCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, AgyCmdTimeout)
		defer cancel()
	}
	execFn := a.ExecCmd
	if execFn == nil {
		execFn = defaultExecCmd
	}
	return execFn(runCtx, a.binaryPath(), args...)
}

// DiscoverModels executes `agy models`, parses effort-grouped models, maps each
// model to its quota pool (using cached or live group descriptions), and writes
// ~/.local/state/model-buddy/models/antigravity.json.
func (a *AntigravityAdapter) DiscoverModels(ctx context.Context) ([]ModelSpec, []PoolMeta, error) {
	out, err := a.runCmd(ctx, "models")
	if err != nil {
		return nil, nil, err
	}

	models := ParseAgyModels(out)
	if len(models) == 0 {
		return nil, nil, fmt.Errorf("agy models: %w", errNoModels)
	}

	// Load group descriptions from usage cache when available; if absent, try live usage.
	var groupDescs map[string]string
	var pools []PoolMeta
	if cache, err := LoadUsageCache(a.Paths, a.ID()); err == nil && cache != nil {
		groupDescs = cache.GroupDescriptions
		for _, p := range cache.Pools {
			pools = append(pools, PoolMeta{ID: p.PoolID, Label: p.PoolLabel})
		}
	}
	if len(groupDescs) == 0 {
		if usageOut, uErr := a.runCmd(ctx, "usage", "--json"); uErr == nil {
			if snaps, descs, pErr := ParseAgyUsage(usageOut, a.now()); pErr == nil {
				groupDescs = descs
				pools = nil
				for _, s := range snaps {
					pools = append(pools, PoolMeta{ID: s.PoolID, Label: s.PoolLabel})
				}
			}
		}
	}

	models = AssignAgyModelPools(models, groupDescs)
	if len(pools) == 0 {
		pools = defaultAgyPools(models)
	}

	_ = SaveModelCatalog(a.Paths, a.ID(), a.now(), models, pools)
	return a.withExtraModels(models), pools, nil
}

func (a *AntigravityAdapter) withExtraModels(models []ModelSpec) []ModelSpec {
	return appendUnknownModels(models, a.ExtraModels, fallbackAgyPoolForModel)
}

func (a *AntigravityAdapter) spawnBackgroundRefresh() error {
	if a.SpawnRefresh != nil {
		return a.SpawnRefresh(a.ID())
	}
	return SpawnDetachedRefresh(a.ID())
}

// FetchQuota performs a live `agy usage --json` fetch and atomically updates the
// usage cache.
func (a *AntigravityAdapter) FetchQuota(ctx context.Context) ([]PoolSnapshot, error) {
	out, err := a.runCmd(ctx, "usage", "--json")
	if err != nil {
		return nil, err
	}
	fetchedAt := a.now()
	snaps, descs, err := ParseAgyUsage(out, fetchedAt)
	if err != nil {
		return nil, err
	}

	cache := UsageCache{
		HarnessID:         a.ID(),
		FetchedAt:         fetchedAt,
		GroupDescriptions: descs,
		Pools:             snaps,
	}
	if err := SaveUsageCache(a.Paths, cache); err != nil {
		return snaps, err
	}

	return snaps, nil
}

// FetchQuotaWithMode implements SWR caching:
//   - Fresh (age <= 60s): return cached snapshots without calling `agy`.
//   - SWR (60s < age <= 30m): return cached snapshots immediately and spawn detached `_refresh`.
//   - Expired (age > 30m or missing) or QuotaModeFresh: synchronous live fetch, falling back
//     to stale cache (or fail-open "none" snapshots) with warning on error.
func (a *AntigravityAdapter) FetchQuotaWithMode(ctx context.Context, mode QuotaFetchMode) (QuotaFetchResult, error) {
	now := a.now()
	cache, cacheErr := LoadUsageCache(a.Paths, a.ID())
	hasCache := cacheErr == nil && cache != nil && !cache.FetchedAt.IsZero() && len(cache.Pools) > 0

	if mode == QuotaModeSWR && hasCache {
		age := now.Sub(cache.FetchedAt)
		if age < 0 {
			age = 0
		}
		if age <= AgyFreshTTL {
			snaps := cloneSnapshots(cache.Pools, false)
			return QuotaFetchResult{
				Snapshots: snaps,
				FromCache: true,
			}, nil
		}
		if age <= AgySWRWindow {
			snaps := cloneSnapshots(cache.Pools, false)
			res := QuotaFetchResult{
				Snapshots: snaps,
				FromCache: true,
			}
			spawnFn := a.SpawnRefresh
			if spawnFn == nil {
				spawnFn = SpawnDetachedRefresh
			}
			if err := spawnFn(a.ID()); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("antigravity background refresh spawn failed: %v", err))
			} else {
				res.SpawnedSWR = true
			}
			return res, nil
		}
	}

	// Synchronous live fetch (QuotaModeFresh, expired cache, or missing cache).
	// Serialize via cross-process flock in StateDir so concurrent `status` + `pick`
	// or parallel sub-agents do not spawn duplicate `agy usage --json` subprocesses.
	syncFetch := func() QuotaFetchResult {
		// Re-check cache freshness after acquiring the lock (in QuotaModeSWR) in case
		// another caller or `_refresh` just wrote a fresh snapshot.
		curCache := cache
		curHasCache := hasCache
		if latest, lErr := LoadUsageCache(a.Paths, a.ID()); lErr == nil && latest != nil && !latest.FetchedAt.IsZero() && len(latest.Pools) > 0 {
			curCache = latest
			curHasCache = true
			if mode == QuotaModeSWR {
				age := a.now().Sub(latest.FetchedAt)
				if age < 0 {
					age = 0
				}
				if age <= AgyFreshTTL {
					return QuotaFetchResult{
						Snapshots: cloneSnapshots(latest.Pools, false),
						FromCache: true,
					}
				}
			}
		}

		snaps, err := a.FetchQuota(ctx)
		if err == nil {
			return QuotaFetchResult{
				Snapshots: snaps,
				FromCache: false,
			}
		}

		if curHasCache {
			staleSnaps := cloneSnapshots(curCache.Pools, true)
			return QuotaFetchResult{
				Snapshots: staleSnaps,
				FromCache: true,
				Warnings: []string{
					fmt.Sprintf("antigravity usage refresh failed (%v); using stale cached snapshot from %s", err, curCache.FetchedAt.Format(time.RFC3339)),
				},
			}
		}

		// Fail open when no cache exists.
		return QuotaFetchResult{
			Snapshots: []PoolSnapshot{
				{
					HarnessID: a.ID(),
					PoolID:    AgyGeminiPoolID,
					PoolLabel: "Gemini Models Pool",
					Source:    "none",
					Stale:     true,
				},
				{
					HarnessID: a.ID(),
					PoolID:    AgyClaudePoolID,
					PoolLabel: "3rd-Party (Claude) Pool",
					Source:    "none",
					Stale:     true,
				},
			},
			Warnings: []string{
				fmt.Sprintf("antigravity quota telemetry unavailable (%v); failing open", err),
			},
		}
	}

	if a.Paths.StateDir != "" {
		var lockedRes QuotaFetchResult
		lockErr := store.WithFileLock(a.Paths.RefreshLockFile(a.ID()), func() error {
			lockedRes = syncFetch()
			return nil
		})
		if lockErr == nil {
			return lockedRes, nil
		}
	}

	return syncFetch(), nil
}

// FormatCLIArgs returns CLI flags for invoking `agy`, preferring RawModelIDs when available.
func (a *AntigravityAdapter) FormatCLIArgs(model string, effort string, catalog []ModelSpec) []string {
	if effort != "" {
		for _, m := range catalog {
			if m.ID == model {
				if rawID, ok := m.RawModelIDs[effort]; ok && rawID != "" {
					return []string{"--model", rawID}
				}
				break
			}
		}
		return []string{"--model", model, "--effort", effort}
	}
	return []string{"--model", model}
}

// StripANSI removes ANSI CSI and OSC escape sequences from s.
func StripANSI(s string) string {
	s = ansiOSCRe.ReplaceAllString(s, "")
	s = ansiCSIRe.ReplaceAllString(s, "")
	return s
}

// ParseAgyModels parses `agy models` stdout (handling `\r` spinner frames and ANSI codes)
// and groups effort-suffixed models under their base ID.
func ParseAgyModels(output []byte) []ModelSpec {
	lines := strings.Split(string(output), "\n")
	byID := make(map[string]*ModelSpec)
	order := make([]string, 0, len(lines))

	for _, line := range lines {
		if idx := strings.LastIndexByte(line, '\r'); idx >= 0 {
			line = line[idx+1:]
		}
		line = strings.TrimSpace(StripANSI(line))
		if line == "" || strings.Contains(line, "Fetching available models") {
			continue
		}

		// Split into rawID (first whitespace-delimited token) and rawLabel (remainder trimmed).
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		rawID := fields[0]
		if !isLikelyModelID(rawID) {
			continue
		}
		// Preserve spacing inside label by taking slice after rawID.
		restIdx := strings.Index(line, rawID) + len(rawID)
		rawLabel := strings.TrimSpace(line[restIdx:])
		if rawLabel == "" {
			continue
		}

		matched := false
		for _, spec := range agyEffortSuffixes {
			if strings.HasSuffix(rawID, spec.idSuffix) && hasSuffixFold(rawLabel, spec.labelSuffix) {
				baseID := strings.TrimSuffix(rawID, spec.idSuffix)
				baseLabel := strings.TrimSpace(rawLabel[:len(rawLabel)-len(spec.labelSuffix)])
				if baseID == "" || baseLabel == "" {
					break
				}
				entry, exists := byID[baseID]
				if !exists {
					entry = &ModelSpec{
						ID:          baseID,
						Label:       baseLabel,
						PoolID:      fallbackAgyPoolForModel(baseID),
						Efforts:     []string{},
						RawModelIDs: map[string]string{},
					}
					byID[baseID] = entry
					order = append(order, baseID)
				}
				if _, seenEffort := entry.RawModelIDs[spec.effort]; !seenEffort {
					entry.Efforts = append(entry.Efforts, spec.effort)
				}
				entry.RawModelIDs[spec.effort] = rawID
				matched = true
				break
			}
		}

		if !matched {
			if _, exists := byID[rawID]; !exists {
				byID[rawID] = &ModelSpec{
					ID:      rawID,
					Label:   rawLabel,
					PoolID:  fallbackAgyPoolForModel(rawID),
					Efforts: []string{},
				}
				order = append(order, rawID)
			}
		}
	}

	result := make([]ModelSpec, 0, len(order))
	for _, id := range order {
		entry := byID[id]
		sortEffortsCanonical(entry.Efforts)
		result = append(result, *entry)
	}
	return result
}

type agyUsageResponse struct {
	Status  string `json:"status"`
	Command struct {
		Name string `json:"name"`
		Data struct {
			Groups []agyUsageGroup `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

type agyUsageGroup struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Buckets     []agyUsageBucket `json:"buckets"`
}

type agyUsageBucket struct {
	ID                string   `json:"id"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

// ParseAgyUsage parses `agy usage --json` output into per-pool PoolSnapshots
// and a map of poolID -> group description for dynamic model-to-pool mapping.
func ParseAgyUsage(output []byte, fetchedAt time.Time) ([]PoolSnapshot, map[string]string, error) {
	cleaned := bytes.TrimSpace(output)
	if idx := bytes.IndexByte(cleaned, '{'); idx > 0 {
		cleaned = cleaned[idx:]
	}

	var resp agyUsageResponse
	if err := json.Unmarshal(cleaned, &resp); err != nil {
		return nil, nil, fmt.Errorf("parse agy usage json: %w", err)
	}
	if resp.Status != "" && !strings.EqualFold(resp.Status, "SUCCESS") {
		return nil, nil, fmt.Errorf("agy usage returned non-success status %q", resp.Status)
	}

	snaps := make([]PoolSnapshot, 0, len(resp.Command.Data.Groups))
	descs := make(map[string]string, len(resp.Command.Data.Groups))

	for _, g := range resp.Command.Data.Groups {
		poolID, poolLabel := mapAgyGroupPool(g)
		descs[poolID] = g.Description

		snap := PoolSnapshot{
			HarnessID: AgyHarnessID,
			PoolID:    poolID,
			PoolLabel: poolLabel,
			FetchedAt: fetchedAt.UTC(),
			Source:    AgyUsageSource,
			Stale:     false,
		}

		for _, b := range g.Buckets {
			rem := 1.0
			if b.RemainingFraction != nil {
				rem = *b.RemainingFraction
			}
			usedPct := clampPct((1.0 - rem) * 100.0)

			var resetAt *time.Time
			if rt := strings.TrimSpace(b.ResetTime); rt != "" {
				if parsed, err := time.Parse(time.RFC3339Nano, rt); err == nil {
					utc := parsed.UTC()
					resetAt = &utc
				}
			}

			win := strings.ToLower(strings.TrimSpace(b.Window))
			switch {
			case win == "weekly" || strings.HasSuffix(strings.ToLower(b.ID), "-weekly"):
				snap.WeeklyUsedPct = usedPct
				snap.WeeklyResetAt = resetAt
			case win == "5h" || strings.HasSuffix(strings.ToLower(b.ID), "-5h"):
				snap.Burst5hPct = usedPct
				snap.Burst5hResetAt = resetAt
			}
		}

		snaps = append(snaps, snap)
	}

	return snaps, descs, nil
}

// AssignAgyModelPools dynamically assigns each model's PoolID by matching its
// display label against `groups[].description` (case-insensitive substring match),
// falling back to prefix rules (`claude-*` / `gpt-*` -> `agy-claude`, others -> `agy-gemini`).
func AssignAgyModelPools(models []ModelSpec, groupDescriptions map[string]string) []ModelSpec {
	out := make([]ModelSpec, len(models))
	copy(out, models)

	poolIDs := sortedMapKeys(groupDescriptions)
	for i := range out {
		labelLower := strings.ToLower(strings.TrimSpace(out[i].Label))
		matched := ""
		if labelLower != "" {
			for _, pid := range poolIDs {
				descLower := strings.ToLower(groupDescriptions[pid])
				if descLower != "" && strings.Contains(descLower, labelLower) {
					matched = pid
					break
				}
			}
		}
		if matched != "" {
			out[i].PoolID = matched
		} else {
			out[i].PoolID = fallbackAgyPoolForModel(out[i].ID)
		}
	}
	return out
}

func mapAgyGroupPool(g agyUsageGroup) (string, string) {
	for _, b := range g.Buckets {
		id := strings.ToLower(b.ID)
		if strings.HasPrefix(id, "gemini-") {
			return AgyGeminiPoolID, "Gemini Models Pool"
		}
		if strings.HasPrefix(id, "3p-") {
			return AgyClaudePoolID, "3rd-Party (Claude) Pool"
		}
	}
	nameLower := strings.ToLower(g.Name)
	if strings.Contains(nameLower, "gemini") {
		return AgyGeminiPoolID, "Gemini Models Pool"
	}
	if strings.Contains(nameLower, "claude") || strings.Contains(nameLower, "gpt") || strings.Contains(nameLower, "3p") {
		return AgyClaudePoolID, "3rd-Party (Claude) Pool"
	}
	slug := slugify(g.Name)
	if slug == "" {
		slug = "default"
	}
	label := strings.TrimSpace(g.Name)
	if label == "" {
		label = slug
	}
	return "agy-" + slug, label
}

func fallbackAgyPoolForModel(modelID string) string {
	lower := strings.ToLower(modelID)
	if strings.HasPrefix(lower, "claude-") || strings.HasPrefix(lower, "gpt-") {
		return AgyClaudePoolID
	}
	return AgyGeminiPoolID
}

func defaultAgyPools(models []ModelSpec) []PoolMeta {
	seen := map[string]bool{}
	var pools []PoolMeta
	add := func(id, label string) {
		if !seen[id] {
			seen[id] = true
			pools = append(pools, PoolMeta{ID: id, Label: label})
		}
	}
	for _, m := range models {
		switch m.PoolID {
		case AgyGeminiPoolID:
			add(AgyGeminiPoolID, "Gemini Models Pool")
		case AgyClaudePoolID:
			add(AgyClaudePoolID, "3rd-Party (Claude) Pool")
		default:
			if m.PoolID != "" {
				add(m.PoolID, m.PoolID)
			}
		}
	}
	if len(pools) == 0 {
		add(AgyGeminiPoolID, "Gemini Models Pool")
		add(AgyClaudePoolID, "3rd-Party (Claude) Pool")
	}
	return pools
}

func isLikelyModelID(s string) bool {
	if s == "" {
		return false
	}
	c := s[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func hasSuffixFold(s, suffix string) bool {
	if len(s) < len(suffix) {
		return false
	}
	return strings.EqualFold(s[len(s)-len(suffix):], suffix)
}

func sortEffortsCanonical(efforts []string) {
	sort.SliceStable(efforts, func(i, j int) bool {
		ri, oki := canonicalEffortRank[efforts[i]]
		rj, okj := canonicalEffortRank[efforts[j]]
		if oki && okj {
			return ri < rj
		}
		if oki {
			return true
		}
		if okj {
			return false
		}
		return efforts[i] < efforts[j]
	})
}

func cloneSnapshots(in []PoolSnapshot, forceStale bool) []PoolSnapshot {
	out := make([]PoolSnapshot, len(in))
	for i, s := range in {
		cp := s
		if s.WeeklyResetAt != nil {
			t := *s.WeeklyResetAt
			cp.WeeklyResetAt = &t
		}
		if s.Burst5hResetAt != nil {
			t := *s.Burst5hResetAt
			cp.Burst5hResetAt = &t
		}
		if forceStale {
			cp.Stale = true
		}
		out[i] = cp
	}
	return out
}
