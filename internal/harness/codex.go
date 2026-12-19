package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
)

const (
	CodexHarnessID       = "codex"
	CodexPoolID          = "codex-main"
	CodexPoolLabel       = "Codex CLI Pool"
	CodexStaleAfter      = 6 * time.Hour
	CodexSourceJSONL     = "codex-jsonl"
	maxCodexSessionFiles = 25
	maxCodexLineBytes    = 4 * 1024 * 1024 // 4 MiB per JSONL line
)

// CodexAdapter integrates OpenAI Codex CLI via a baseline model catalog,
// observed session models, extra_models, and ~/.codex/sessions/ JSONL rate_limits parsing.
type CodexAdapter struct {
	Paths       store.Paths
	Inflight    *store.InflightStore
	SessionsDir string
	ExtraModels []string
	Now         func() time.Time
}

// NewCodexAdapter constructs a CodexAdapter using ~/.codex/sessions by default.
func NewCodexAdapter(paths store.Paths, inflight *store.InflightStore) *CodexAdapter {
	home, _ := os.UserHomeDir()
	sessionsDir := ""
	if home != "" {
		sessionsDir = filepath.Join(home, ".codex", "sessions")
	}
	return &CodexAdapter{
		Paths:       paths,
		Inflight:    inflight,
		SessionsDir: sessionsDir,
		Now:         time.Now,
	}
}

func (c *CodexAdapter) ID() string           { return CodexHarnessID }
func (c *CodexAdapter) DisplayName() string  { return "Codex CLI" }
func (c *CodexAdapter) Binary() string       { return "codex" }
func (c *CodexAdapter) SourceLabel() string  { return "~/.codex/sessions JSONL" }
func (c *CodexAdapter) DiscoveryCmd() string { return "~/.codex/sessions" }

func (c *CodexAdapter) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

// DiscoverModels builds the Codex CLI model catalog from baseline models,
// observed session models in ~/.codex/sessions/, cached usage observed_model_id,
// and configured extra_models.
func (c *CodexAdapter) DiscoverModels(_ context.Context) ([]ModelSpec, []PoolMeta, error) {
	models := []ModelSpec{
		{
			ID:      "gpt-5.3-codex",
			Label:   "GPT-5.3 Codex",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high", "xhigh"},
		},
		{
			ID:      "gpt-5.2-codex",
			Label:   "GPT-5.2 Codex",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high", "xhigh"},
		},
		{
			ID:      "gpt-5.1-codex",
			Label:   "GPT-5.1 Codex",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high"},
		},
		{
			ID:      "gpt-5.1-codex-mini",
			Label:   "GPT-5.1 Codex Mini",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high"},
		},
		{
			ID:      "o3",
			Label:   "o3",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high"},
		},
		{
			ID:      "o4-mini",
			Label:   "o4-mini",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high"},
		},
	}

	seen := make(map[string]bool, len(models))
	for _, m := range models {
		seen[m.ID] = true
	}

	observed := c.scanObservedSessionModels()
	if usage, err := LoadUsageCache(c.Paths, c.ID()); err == nil && usage != nil {
		if obs := strings.TrimSpace(usage.ObservedModelID); obs != "" {
			observed = append(observed, obs)
		}
	}

	sort.Strings(observed)
	for _, id := range observed {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, ModelSpec{
			ID:      id,
			Label:   codexModelLabel(id),
			PoolID:  CodexPoolID,
			Efforts: codexEffortsForModel(id),
		})
	}

	for _, extra := range c.ExtraModels {
		extra = strings.TrimSpace(extra)
		if extra == "" || seen[extra] {
			continue
		}
		seen[extra] = true
		models = append(models, ModelSpec{
			ID:      extra,
			Label:   codexModelLabel(extra),
			PoolID:  CodexPoolID,
			Efforts: codexEffortsForModel(extra),
		})
	}

	pools := []PoolMeta{
		{ID: CodexPoolID, Label: CodexPoolLabel},
	}

	_ = SaveModelCatalog(c.Paths, c.ID(), c.now(), models, pools)
	return models, pools, nil
}

// FetchQuota scans recent JSONL session logs under SessionsDir for the newest
// rate_limits entry, handles expired window rollover, detects staleness (>6h),
// and fails open with Source="none" when missing.
func (c *CodexAdapter) FetchQuota(_ context.Context) ([]PoolSnapshot, error) {
	now := c.now()

	entry, observedModel, found, err := c.readLatestSessionRateLimits()
	if err != nil {
		return nil, err
	}

	if !found {
		return []PoolSnapshot{
			{
				HarnessID: c.ID(),
				PoolID:    CodexPoolID,
				PoolLabel: CodexPoolLabel,
				Source:    "none",
				Stale:     true,
			},
		}, nil
	}

	snap := PoolSnapshot{
		HarnessID:      c.ID(),
		PoolID:         CodexPoolID,
		PoolLabel:      CodexPoolLabel,
		WeeklyUsedPct:  clampPct(entry.weeklyUsedPct),
		WeeklyResetAt:  entry.weeklyResetAt,
		Burst5hPct:     clampPct(entry.burst5hPct),
		Burst5hResetAt: entry.burst5hResetAt,
		FetchedAt:      entry.fetchedAt.UTC(),
		Source:         CodexSourceJSONL,
		Stale:          false,
	}

	// Persist raw parsed observation to usage cache and prune superseded reservations.
	_ = SaveUsageCache(c.Paths, UsageCache{
		HarnessID:       c.ID(),
		FetchedAt:       snap.FetchedAt,
		ObservedModelID: observedModel,
		Pools:           []PoolSnapshot{snap},
	})
	if c.Inflight != nil {
		_, _ = c.Inflight.PruneSuperseded(c.ID(), map[string]time.Time{
			CodexPoolID: snap.FetchedAt,
		})
	}

	// Roll over expired windows so fresh windows are never falsely blocked.
	if snap.WeeklyResetAt != nil {
		t := snap.WeeklyResetAt.UTC()
		if now.After(t) {
			snap.WeeklyUsedPct = 0
			snap.WeeklyResetAt = nil
		} else {
			snap.WeeklyResetAt = &t
		}
	}
	if snap.Burst5hResetAt != nil {
		t := snap.Burst5hResetAt.UTC()
		if now.After(t) {
			snap.Burst5hPct = 0
			snap.Burst5hResetAt = nil
		} else {
			snap.Burst5hResetAt = &t
		}
	}

	snap.Stale = snap.FetchedAt.IsZero() || now.Sub(snap.FetchedAt) > CodexStaleAfter
	return []PoolSnapshot{snap}, nil
}

// FetchQuotaWithMode wraps FetchQuota with fail-open diagnostics.
func (c *CodexAdapter) FetchQuotaWithMode(ctx context.Context, _ QuotaFetchMode) (QuotaFetchResult, error) {
	snaps, err := c.FetchQuota(ctx)
	if err != nil {
		return QuotaFetchResult{
			Snapshots: []PoolSnapshot{
				{
					HarnessID: c.ID(),
					PoolID:    CodexPoolID,
					PoolLabel: CodexPoolLabel,
					Source:    "none",
					Stale:     true,
				},
			},
			Warnings: []string{fmt.Sprintf("codex session rate_limits read failed (%v); failing open", err)},
		}, nil
	}

	res := QuotaFetchResult{
		Snapshots: snaps,
		FromCache: true,
	}
	if len(snaps) > 0 && snaps[0].Source == "none" {
		res.Warnings = append(res.Warnings, "codex quota telemetry missing; no rate_limits entries found in ~/.codex/sessions")
	} else if len(snaps) > 0 && snaps[0].Stale {
		res.Warnings = append(res.Warnings, fmt.Sprintf("codex quota telemetry is stale (last updated %s)", snaps[0].FetchedAt.Format(time.RFC3339)))
	}
	return res, nil
}

// FormatCLIArgs returns CLI flags for invoking `codex`.
func (c *CodexAdapter) FormatCLIArgs(model string, effort string, catalog []ModelSpec) []string {
	if effort != "" {
		for _, m := range catalog {
			if m.ID == model {
				if rawID, ok := m.RawModelIDs[effort]; ok && rawID != "" {
					return []string{"--model", rawID}
				}
				break
			}
		}
		return []string{"--model", model, "-c", "model_reasoning_effort=" + effort}
	}
	return []string{"--model", model}
}

type codexSessionFile struct {
	path    string
	modTime time.Time
}

type codexRateLimitEntry struct {
	fetchedAt      time.Time
	weeklyUsedPct  float64
	weeklyResetAt  *time.Time
	burst5hPct     float64
	burst5hResetAt *time.Time
}

func (c *CodexAdapter) listRecentSessionFiles() ([]codexSessionFile, error) {
	if strings.TrimSpace(c.SessionsDir) == "" {
		return nil, nil
	}
	if _, err := os.Stat(c.SessionsDir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	var files []codexSessionFile
	err := filepath.WalkDir(c.SessionsDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			// Skip unreadable subdirectories/files gracefully.
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		files = append(files, codexSessionFile{
			path:    path,
			modTime: info.ModTime().UTC(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(files, func(i, j int) bool {
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.After(files[j].modTime)
		}
		return files[i].path > files[j].path
	})

	if len(files) > maxCodexSessionFiles {
		files = files[:maxCodexSessionFiles]
	}
	return files, nil
}

func (c *CodexAdapter) readLatestSessionRateLimits() (codexRateLimitEntry, string, bool, error) {
	files, err := c.listRecentSessionFiles()
	if err != nil {
		return codexRateLimitEntry{}, "", false, err
	}
	if len(files) == 0 {
		return codexRateLimitEntry{}, "", false, nil
	}

	var (
		best          codexRateLimitEntry
		found         bool
		observedModel string
	)

	for _, f := range files {
		entry, model, ok := parseCodexSessionFile(f.path, f.modTime)
		if observedModel == "" && model != "" {
			observedModel = model
		}
		if !ok {
			continue
		}
		if !found || entry.fetchedAt.After(best.fetchedAt) {
			best = entry
			found = true
			if model != "" {
				observedModel = model
			}
		}
	}

	return best, observedModel, found, nil
}

func (c *CodexAdapter) scanObservedSessionModels() []string {
	files, err := c.listRecentSessionFiles()
	if err != nil || len(files) == 0 {
		return nil
	}

	seen := make(map[string]bool)
	var models []string
	for _, f := range files {
		for _, m := range scanModelsInCodexFile(f.path) {
			if !seen[m] {
				seen[m] = true
				models = append(models, m)
			}
		}
	}
	return models
}

type codexJSONLLine struct {
	Timestamp  string           `json:"timestamp"`
	Type       string           `json:"type"`
	Model      string           `json:"model"`
	RateLimits *codexRateLimits `json:"rate_limits"`
	Payload    *struct {
		Type       string           `json:"type"`
		Model      string           `json:"model"`
		RateLimits *codexRateLimits `json:"rate_limits"`
	} `json:"payload"`
}

type codexRateLimits struct {
	Primary   *codexRateWindow `json:"primary"`
	Secondary *codexRateWindow `json:"secondary"`
	FiveHour  *codexRateWindow `json:"five_hour"`
	SevenDay  *codexRateWindow `json:"seven_day"`
}

type codexRateWindow struct {
	UsedPercent     *float64        `json:"used_percent"`
	UsedPercentage  *float64        `json:"used_percentage"`
	WindowMinutes   int             `json:"window_minutes"`
	ResetsAt        json.RawMessage `json:"resets_at"`
	ResetsInSeconds *float64        `json:"resets_in_seconds"`
}

func (w *codexRateWindow) usedPct() (float64, bool) {
	if w == nil {
		return 0, false
	}
	if w.UsedPercent != nil {
		return *w.UsedPercent, true
	}
	if w.UsedPercentage != nil {
		return *w.UsedPercentage, true
	}
	return 0, false
}

func (w *codexRateWindow) resetTime(entryTime time.Time) *time.Time {
	if w == nil {
		return nil
	}
	if len(w.ResetsAt) > 0 {
		raw := strings.TrimSpace(string(w.ResetsAt))
		if raw != "" && raw != "null" {
			// RFC3339 string?
			if strings.HasPrefix(raw, `"`) {
				var s string
				if json.Unmarshal(w.ResetsAt, &s) == nil {
					if parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s)); err == nil {
						t := parsed.UTC()
						return &t
					}
				}
			} else {
				// Unix epoch seconds (int or float).
				if sec, err := strconv.ParseFloat(raw, 64); err == nil && sec > 0 {
					t := time.Unix(int64(sec), 0).UTC()
					return &t
				}
			}
		}
	}
	if w.ResetsInSeconds != nil && *w.ResetsInSeconds > 0 && !entryTime.IsZero() {
		t := entryTime.Add(time.Duration(*w.ResetsInSeconds * float64(time.Second))).UTC()
		return &t
	}
	return nil
}

func parseCodexSessionFile(path string, fallbackTime time.Time) (codexRateLimitEntry, string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return codexRateLimitEntry{}, "", false
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), maxCodexLineBytes)

	var (
		best          codexRateLimitEntry
		found         bool
		observedModel string
	)

	for scanner.Scan() {
		lineBytes := bytesTrimSpace(scanner.Bytes())
		if len(lineBytes) == 0 || lineBytes[0] != '{' {
			continue
		}

		var line codexJSONLLine
		if err := json.Unmarshal(lineBytes, &line); err != nil {
			continue
		}

		if m := extractCodexLineModel(line); m != "" {
			observedModel = m
		}

		rl := line.RateLimits
		if rl == nil && line.Payload != nil {
			rl = line.Payload.RateLimits
		}
		if rl == nil {
			continue
		}

		entryTime := fallbackTime.UTC()
		if ts := strings.TrimSpace(line.Timestamp); ts != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, ts); err == nil {
				entryTime = parsed.UTC()
			}
		}

		entry, ok := parseCodexRateLimits(rl, entryTime)
		if !ok {
			continue
		}
		if !found || !entry.fetchedAt.Before(best.fetchedAt) {
			best = entry
			found = true
		}
	}

	return best, observedModel, found
}

func parseCodexRateLimits(rl *codexRateLimits, entryTime time.Time) (codexRateLimitEntry, bool) {
	if rl == nil {
		return codexRateLimitEntry{}, false
	}

	entry := codexRateLimitEntry{
		fetchedAt: entryTime.UTC(),
	}
	hasData := false

	applyWindow := func(w *codexRateWindow, defaultWeekly bool) {
		if w == nil {
			return
		}
		pct, ok := w.usedPct()
		if !ok {
			return
		}
		hasData = true
		resetAt := w.resetTime(entryTime)

		isWeekly := defaultWeekly
		if w.WindowMinutes > 0 {
			isWeekly = w.WindowMinutes >= 24*60
		}
		if isWeekly {
			entry.weeklyUsedPct = clampPct(pct)
			entry.weeklyResetAt = resetAt
		} else {
			entry.burst5hPct = clampPct(pct)
			entry.burst5hResetAt = resetAt
		}
	}

	// Codex CLI uses primary (5h / 300m) and secondary (7d / 10080m).
	applyWindow(rl.Primary, false)
	applyWindow(rl.Secondary, true)
	// Also support explicit five_hour / seven_day keys if present.
	applyWindow(rl.FiveHour, false)
	applyWindow(rl.SevenDay, true)

	return entry, hasData
}

func scanModelsInCodexFile(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), maxCodexLineBytes)

	seen := map[string]bool{}
	var out []string
	for scanner.Scan() {
		lineBytes := bytesTrimSpace(scanner.Bytes())
		if len(lineBytes) == 0 || lineBytes[0] != '{' {
			continue
		}
		var line codexJSONLLine
		if err := json.Unmarshal(lineBytes, &line); err != nil {
			continue
		}
		if m := extractCodexLineModel(line); m != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

func extractCodexLineModel(line codexJSONLLine) string {
	if line.Payload != nil {
		if m := strings.TrimSpace(line.Payload.Model); m != "" {
			return m
		}
	}
	return strings.TrimSpace(line.Model)
}

func bytesTrimSpace(b []byte) []byte {
	start := 0
	for start < len(b) && (b[start] == ' ' || b[start] == '\t' || b[start] == '\r' || b[start] == '\n') {
		start++
	}
	end := len(b)
	for end > start && (b[end-1] == ' ' || b[end-1] == '\t' || b[end-1] == '\r' || b[end-1] == '\n') {
		end--
	}
	return b[start:end]
}

func codexModelLabel(id string) string {
	lower := strings.ToLower(id)
	switch {
	case strings.HasPrefix(lower, "gpt-"):
		return "GPT-" + strings.TrimPrefix(id, id[:4])
	default:
		return id
	}
}

func codexEffortsForModel(id string) []string {
	lower := strings.ToLower(id)
	if strings.Contains(lower, "5.3") || strings.Contains(lower, "5.2") || strings.Contains(lower, "pro") {
		return []string{"low", "medium", "high", "xhigh"}
	}
	return []string{"low", "medium", "high"}
}
