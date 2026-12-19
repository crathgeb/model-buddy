package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
)

const (
	ClaudeHarnessID  = "claude-code"
	ClaudePoolID     = "claude-main"
	ClaudePoolLabel  = "Claude Code Main Pool"
	ClaudeStaleAfter = 6 * time.Hour
	ClaudeSourceShim = "claude-statusline"
)

// ClaudeCodeAdapter integrates Claude Code via stable aliases, ~/.claude/settings.json,
// and a non-destructive statusLine telemetry shim.
type ClaudeCodeAdapter struct {
	Paths              store.Paths
	Inflight           *store.InflightStore
	ClaudeSettingsPath string
	ExtraModels        []string
	SelfBinary         string
	Now                func() time.Time
}

// NewClaudeCodeAdapter constructs a ClaudeCodeAdapter using default home paths.
func NewClaudeCodeAdapter(paths store.Paths, inflight *store.InflightStore) *ClaudeCodeAdapter {
	home, _ := os.UserHomeDir()
	settingsPath := ""
	if home != "" {
		settingsPath = filepath.Join(home, ".claude", "settings.json")
	}
	return &ClaudeCodeAdapter{
		Paths:              paths,
		Inflight:           inflight,
		ClaudeSettingsPath: settingsPath,
		Now:                time.Now,
	}
}

func (c *ClaudeCodeAdapter) ID() string           { return ClaudeHarnessID }
func (c *ClaudeCodeAdapter) DisplayName() string  { return "Claude Code" }
func (c *ClaudeCodeAdapter) Binary() string       { return "claude" }
func (c *ClaudeCodeAdapter) SourceLabel() string  { return "Claude statusLine shim" }
func (c *ClaudeCodeAdapter) DiscoveryCmd() string { return "~/.claude/settings.json" }

func (c *ClaudeCodeAdapter) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func (c *ClaudeCodeAdapter) selfBinary() string {
	if c.SelfBinary != "" {
		return c.SelfBinary
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		return exe
	}
	return "model-buddy"
}

// DiscoverModels builds the Claude Code catalog from stable aliases (opus, sonnet, haiku),
// ~/.claude/settings.json modelSettings, observed_model_id in usage cache, fable detection,
// and configured extra_models.
func (c *ClaudeCodeAdapter) DiscoverModels(_ context.Context) ([]ModelSpec, []PoolMeta, error) {
	models := []ModelSpec{
		{
			ID:      "opus",
			Label:   "Claude Opus (alias)",
			PoolID:  ClaudePoolID,
			Efforts: []string{"low", "medium", "high", "xhigh", "max"},
		},
		{
			ID:      "sonnet",
			Label:   "Claude Sonnet (alias)",
			PoolID:  ClaudePoolID,
			Efforts: []string{"low", "medium", "high"},
		},
		{
			ID:      "haiku",
			Label:   "Claude Haiku (alias)",
			PoolID:  ClaudePoolID,
			Efforts: []string{},
		},
	}

	seen := map[string]bool{
		"opus":   true,
		"sonnet": true,
		"haiku":  true,
	}

	observed := make([]string, 0)
	fableDetected := false

	// 1. Read ~/.claude/settings.json modelSettings keys.
	if c.ClaudeSettingsPath != "" {
		if data, err := os.ReadFile(c.ClaudeSettingsPath); err == nil {
			var settings struct {
				ModelSettings map[string]any `json:"modelSettings"`
			}
			if json.Unmarshal(data, &settings) == nil && len(settings.ModelSettings) > 0 {
				keys := sortedMapKeys(settings.ModelSettings)
				for _, k := range keys {
					k = strings.TrimSpace(k)
					if k == "" {
						continue
					}
					if strings.Contains(strings.ToLower(k), "fable") {
						fableDetected = true
					}
					observed = append(observed, k)
				}
			}
		}
	}

	// 2. Inspect usage/claude-code.json observed_model_id.
	if usage, err := LoadUsageCache(c.Paths, c.ID()); err == nil && usage != nil {
		if obs := strings.TrimSpace(usage.ObservedModelID); obs != "" {
			if strings.Contains(strings.ToLower(obs), "fable") {
				fableDetected = true
			}
			observed = append(observed, obs)
		}
	}

	// 3. Also check ExtraModels for fable detection.
	for _, em := range c.ExtraModels {
		if strings.Contains(strings.ToLower(em), "fable") {
			fableDetected = true
		}
	}

	if fableDetected && !seen["fable"] {
		seen["fable"] = true
		models = append(models, ModelSpec{
			ID:      "fable",
			Label:   "Claude Fable (alias)",
			PoolID:  ClaudePoolID,
			Efforts: []string{"low", "medium", "high", "xhigh", "max"},
		})
	}

	// Append concrete observed model IDs (sorted, deduplicated).
	sort.Strings(observed)
	for _, id := range observed {
		if seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, ModelSpec{
			ID:      id,
			Label:   claudeConcreteLabel(id),
			PoolID:  ClaudePoolID,
			Efforts: claudeEffortsForModel(id),
		})
	}

	// Append configured extra_models (deduplicated).
	for _, extra := range c.ExtraModels {
		extra = strings.TrimSpace(extra)
		if extra == "" || seen[extra] {
			continue
		}
		seen[extra] = true
		models = append(models, ModelSpec{
			ID:      extra,
			Label:   claudeConcreteLabel(extra),
			PoolID:  ClaudePoolID,
			Efforts: claudeEffortsForModel(extra),
		})
	}

	pools := []PoolMeta{
		{ID: ClaudePoolID, Label: ClaudePoolLabel},
	}

	_ = SaveModelCatalog(c.Paths, c.ID(), c.now(), models, pools)
	return models, pools, nil
}

// FetchQuota reads ~/.local/state/model-buddy/usage/claude-code.json, rolls over
// expired reset windows to 0%, and marks snapshots older than 6h as stale.
func (c *ClaudeCodeAdapter) FetchQuota(_ context.Context) ([]PoolSnapshot, error) {
	now := c.now()
	cache, err := LoadUsageCache(c.Paths, c.ID())
	if err != nil {
		return nil, err
	}
	if cache == nil || len(cache.Pools) == 0 {
		return []PoolSnapshot{
			{
				HarnessID: c.ID(),
				PoolID:    ClaudePoolID,
				PoolLabel: ClaudePoolLabel,
				Source:    "none",
				Stale:     true,
			},
		}, nil
	}

	out := make([]PoolSnapshot, len(cache.Pools))
	for i, s := range cache.Pools {
		cp := s
		cp.HarnessID = c.ID()
		if cp.PoolID == "" {
			cp.PoolID = ClaudePoolID
		}
		if cp.PoolLabel == "" {
			cp.PoolLabel = ClaudePoolLabel
		}

		// Roll over expired windows so fresh windows are never falsely blocked.
		if cp.WeeklyResetAt != nil {
			t := cp.WeeklyResetAt.UTC()
			if now.After(t) {
				cp.WeeklyUsedPct = 0
				cp.WeeklyResetAt = nil
			} else {
				cp.WeeklyResetAt = &t
			}
		}
		if cp.Burst5hResetAt != nil {
			t := cp.Burst5hResetAt.UTC()
			if now.After(t) {
				cp.Burst5hPct = 0
				cp.Burst5hResetAt = nil
			} else {
				cp.Burst5hResetAt = &t
			}
		}

		cp.Stale = cp.FetchedAt.IsZero() || now.Sub(cp.FetchedAt) > ClaudeStaleAfter
		out[i] = cp
	}
	return out, nil
}

// FetchQuotaWithMode wraps FetchQuota with fail-open diagnostics.
func (c *ClaudeCodeAdapter) FetchQuotaWithMode(ctx context.Context, _ QuotaFetchMode) (QuotaFetchResult, error) {
	snaps, err := c.FetchQuota(ctx)
	if err != nil {
		return QuotaFetchResult{
			Snapshots: []PoolSnapshot{
				{
					HarnessID: c.ID(),
					PoolID:    ClaudePoolID,
					PoolLabel: ClaudePoolLabel,
					Source:    "none",
					Stale:     true,
				},
			},
			Warnings: []string{fmt.Sprintf("claude-code usage cache read failed: %v", err)},
		}, nil
	}
	res := QuotaFetchResult{
		Snapshots: snaps,
		FromCache: true,
	}
	if len(snaps) > 0 && snaps[0].Source == "none" {
		if c.IsStatuslineInstalled() {
			res.Warnings = append(res.Warnings, "claude-code telemetry shim installed; run any Claude Code prompt to record live quota")
		} else {
			res.Warnings = append(res.Warnings, "claude-code quota telemetry missing; run 'model-buddy setup claude-code'")
		}
	} else if len(snaps) > 0 && snaps[0].Stale {
		res.Warnings = append(res.Warnings, fmt.Sprintf("claude-code quota telemetry is stale (last updated %s)", snaps[0].FetchedAt.Format(time.RFC3339)))
	}
	return res, nil
}

// FormatCLIArgs returns CLI flags for invoking `claude`.
func (c *ClaudeCodeAdapter) FormatCLIArgs(model string, effort string, _ []ModelSpec) []string {
	if effort != "" {
		return []string{"--model", model, "--effort", effort}
	}
	return []string{"--model", model}
}

// ClaudeStatuslinePayload models the stdin JSON Claude Code sends to statusLine.command.
type ClaudeStatuslinePayload struct {
	Model *struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"model"`
	RateLimits *struct {
		FiveHour *struct {
			UsedPercentage float64 `json:"used_percentage"`
			ResetsAt       int64   `json:"resets_at"`
		} `json:"five_hour"`
		SevenDay *struct {
			UsedPercentage float64 `json:"used_percentage"`
			ResetsAt       int64   `json:"resets_at"`
		} `json:"seven_day"`
	} `json:"rate_limits"`
}

// IngestStatusline parses Claude Code statusLine JSON stdin, atomically updates
// ~/.local/state/model-buddy/usage/claude-code.json, and prunes superseded reservations.
func (c *ClaudeCodeAdapter) IngestStatusline(stdin []byte) error {
	var payload ClaudeStatuslinePayload
	if err := json.Unmarshal(stdin, &payload); err != nil {
		return fmt.Errorf("parse claude statusline json: %w", err)
	}

	now := c.now()
	existing, _ := LoadUsageCache(c.Paths, c.ID())

	observedModel := ""
	if payload.Model != nil {
		observedModel = strings.TrimSpace(payload.Model.ID)
	}
	if observedModel == "" && existing != nil {
		observedModel = existing.ObservedModelID
	}

	if payload.RateLimits == nil {
		// Preserve existing quota snapshot if rate_limits is absent; still record observed model.
		if existing != nil && observedModel != existing.ObservedModelID {
			existing.ObservedModelID = observedModel
			return SaveUsageCache(c.Paths, *existing)
		}
		return nil
	}

	snap := PoolSnapshot{
		HarnessID: c.ID(),
		PoolID:    ClaudePoolID,
		PoolLabel: ClaudePoolLabel,
		FetchedAt: now,
		Source:    ClaudeSourceShim,
		Stale:     false,
	}

	if payload.RateLimits.SevenDay != nil {
		snap.WeeklyUsedPct = clampPct(payload.RateLimits.SevenDay.UsedPercentage)
		if payload.RateLimits.SevenDay.ResetsAt > 0 {
			t := time.Unix(payload.RateLimits.SevenDay.ResetsAt, 0).UTC()
			snap.WeeklyResetAt = &t
		}
	}
	if payload.RateLimits.FiveHour != nil {
		snap.Burst5hPct = clampPct(payload.RateLimits.FiveHour.UsedPercentage)
		if payload.RateLimits.FiveHour.ResetsAt > 0 {
			t := time.Unix(payload.RateLimits.FiveHour.ResetsAt, 0).UTC()
			snap.Burst5hResetAt = &t
		}
	}

	cache := UsageCache{
		HarnessID:       c.ID(),
		FetchedAt:       now,
		ObservedModelID: observedModel,
		Pools:           []PoolSnapshot{snap},
	}
	if err := SaveUsageCache(c.Paths, cache); err != nil {
		return err
	}

	if c.Inflight != nil {
		_, _ = c.Inflight.PruneSuperseded(c.ID(), map[string]time.Time{
			ClaudePoolID: now,
		})
	}
	return nil
}

// ClaudeSetupResult describes the result of `model-buddy setup claude-code`.
type ClaudeSetupResult struct {
	Action           string `json:"action"` // "installed" | "already_installed" | "uninstalled"
	SettingsPath     string `json:"settings_path"`
	ShimPath         string `json:"shim_path"`
	BackupPath       string `json:"backup_path,omitempty"`
	ChainedUpstream  string `json:"chained_upstream,omitempty"`
	RestoredUpstream string `json:"restored_upstream,omitempty"`
}

// IsStatuslineInstalled reports whether ~/.claude/settings.json currently
// points statusLine.command at model-buddy's telemetry shim.
func (c *ClaudeCodeAdapter) IsStatuslineInstalled() bool {
	if c.ClaudeSettingsPath == "" {
		return false
	}
	settings, _, existed, err := readSettingsMap(c.ClaudeSettingsPath)
	if err != nil || !existed {
		return false
	}
	cmd := extractStatusLineCmd(settings)
	return isOurStatuslineCmd(cmd, c.Paths.ClaudeStatuslineShim())
}

// SetupStatusline non-destructively installs or uninstalls the Claude Code statusLine shim.
func (c *ClaudeCodeAdapter) SetupStatusline(uninstall bool) (ClaudeSetupResult, error) {
	if c.ClaudeSettingsPath == "" {
		return ClaudeSetupResult{}, errors.New("cannot resolve ~/.claude/settings.json path")
	}

	shimPath := c.Paths.ClaudeStatuslineShim()
	upstreamPath := c.Paths.ClaudeStatuslineUpstream()
	backupPath := c.ClaudeSettingsPath + ".model-buddy.bak"

	settings, rawOrig, existed, err := readSettingsMap(c.ClaudeSettingsPath)
	if err != nil {
		return ClaudeSetupResult{}, err
	}

	if uninstall {
		return c.uninstallStatusline(settings, existed, shimPath, upstreamPath)
	}

	// Check existing statusLine.command.
	existingCmd := extractStatusLineCmd(settings)
	alreadyInstalled := isOurStatuslineCmd(existingCmd, shimPath)

	var chainedUpstream string
	if !alreadyInstalled && existingCmd != "" {
		chainedUpstream = existingCmd
		if err := store.AtomicWriteFile(upstreamPath, []byte(existingCmd+"\n"), store.FilePerm); err != nil {
			return ClaudeSetupResult{}, fmt.Errorf("save upstream statusline command: %w", err)
		}
	} else if alreadyInstalled {
		if data, err := os.ReadFile(upstreamPath); err == nil {
			chainedUpstream = strings.TrimSpace(string(data))
		}
	} else {
		_ = os.Remove(upstreamPath)
	}

	// Write/update wrapper shim script.
	script := buildClaudeShimScript(c.selfBinary(), upstreamPath)
	if err := store.AtomicWriteFile(shimPath, []byte(script), store.ExecPerm); err != nil {
		return ClaudeSetupResult{}, fmt.Errorf("write statusline shim %s: %w", shimPath, err)
	}

	res := ClaudeSetupResult{
		SettingsPath:    c.ClaudeSettingsPath,
		ShimPath:        shimPath,
		ChainedUpstream: chainedUpstream,
	}

	if alreadyInstalled {
		res.Action = "already_installed"
		return res, nil
	}

	// Create backup on first install only if original file existed and no backup exists yet.
	if existed {
		if _, err := os.Stat(backupPath); errors.Is(err, os.ErrNotExist) {
			if err := store.AtomicWriteFile(backupPath, rawOrig, store.FilePerm); err != nil {
				return ClaudeSetupResult{}, fmt.Errorf("create settings backup %s: %w", backupPath, err)
			}
			res.BackupPath = backupPath
		}
	}

	// Update statusLine entry while preserving all unrelated keys.
	var slMap map[string]any
	if rawSL, ok := settings["statusLine"].(map[string]any); ok {
		slMap = rawSL
	} else {
		slMap = map[string]any{}
	}
	if _, hasType := slMap["type"]; !hasType {
		slMap["type"] = "command"
	}
	slMap["command"] = shimPath
	settings["statusLine"] = slMap

	if err := store.AtomicWriteJSON(c.ClaudeSettingsPath, settings, store.FilePerm); err != nil {
		return ClaudeSetupResult{}, fmt.Errorf("write %s: %w", c.ClaudeSettingsPath, err)
	}

	res.Action = "installed"
	return res, nil
}

func (c *ClaudeCodeAdapter) uninstallStatusline(settings map[string]any, existed bool, shimPath, upstreamPath string) (ClaudeSetupResult, error) {
	res := ClaudeSetupResult{
		Action:       "uninstalled",
		SettingsPath: c.ClaudeSettingsPath,
		ShimPath:     shimPath,
	}

	upstreamCmd := ""
	if data, err := os.ReadFile(upstreamPath); err == nil {
		upstreamCmd = strings.TrimSpace(string(data))
	}

	existingCmd := extractStatusLineCmd(settings)
	if existed {
		if upstreamCmd != "" {
			var slMap map[string]any
			if rawSL, ok := settings["statusLine"].(map[string]any); ok {
				slMap = rawSL
			} else {
				slMap = map[string]any{"type": "command"}
			}
			slMap["command"] = upstreamCmd
			settings["statusLine"] = slMap
			res.RestoredUpstream = upstreamCmd
			if err := store.AtomicWriteJSON(c.ClaudeSettingsPath, settings, store.FilePerm); err != nil {
				return ClaudeSetupResult{}, fmt.Errorf("restore %s: %w", c.ClaudeSettingsPath, err)
			}
		} else if isOurStatuslineCmd(existingCmd, shimPath) {
			delete(settings, "statusLine")
			if err := store.AtomicWriteJSON(c.ClaudeSettingsPath, settings, store.FilePerm); err != nil {
				return ClaudeSetupResult{}, fmt.Errorf("update %s: %w", c.ClaudeSettingsPath, err)
			}
		}
	}

	_ = os.Remove(shimPath)
	_ = os.Remove(upstreamPath)
	return res, nil
}

func readSettingsMap(path string) (map[string]any, []byte, bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, raw, true, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, nil, true, fmt.Errorf("parse %s: %w", path, err)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, raw, true, nil
}

func extractStatusLineCmd(settings map[string]any) string {
	sl, ok := settings["statusLine"].(map[string]any)
	if !ok {
		return ""
	}
	cmd, _ := sl["command"].(string)
	return strings.TrimSpace(cmd)
}

func isOurStatuslineCmd(cmd, shimPath string) bool {
	if cmd == "" {
		return false
	}
	if cmd == shimPath {
		return true
	}
	if strings.Contains(cmd, "model-buddy _shim claude-statusline") {
		return true
	}
	if strings.HasSuffix(cmd, filepath.Join("shims", "claude-statusline.sh")) {
		return true
	}
	return false
}

func buildClaudeShimScript(selfBinary, upstreamPath string) string {
	return fmt.Sprintf(`#!/bin/sh
set -u
TMP_STDIN="$(mktemp "${TMPDIR:-/tmp}/model-buddy-cc-stdin.XXXXXX")"
trap 'rm -f "$TMP_STDIN"' EXIT INT TERM
cat > "$TMP_STDIN"

%s _shim claude-statusline < "$TMP_STDIN" >/dev/null 2>&1 || true

UPSTREAM_FILE=%s
if [ -s "$UPSTREAM_FILE" ]; then
  UPSTREAM_CMD="$(cat "$UPSTREAM_FILE")"
  if [ -n "$UPSTREAM_CMD" ]; then
    sh -c "$UPSTREAM_CMD" < "$TMP_STDIN"
    exit $?
  fi
fi
printf '\n'
`, posixShellQuote(selfBinary), posixShellQuote(upstreamPath))
}

func posixShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func claudeConcreteLabel(id string) string {
	lower := strings.ToLower(id)
	switch {
	case strings.Contains(lower, "opus"):
		return fmt.Sprintf("Claude Opus (%s)", id)
	case strings.Contains(lower, "sonnet"):
		return fmt.Sprintf("Claude Sonnet (%s)", id)
	case strings.Contains(lower, "fable"):
		return fmt.Sprintf("Claude Fable (%s)", id)
	case strings.Contains(lower, "haiku"):
		return fmt.Sprintf("Claude Haiku (%s)", id)
	default:
		return id
	}
}

func claudeEffortsForModel(id string) []string {
	lower := strings.ToLower(id)
	switch {
	case strings.Contains(lower, "opus"), strings.Contains(lower, "fable"):
		return []string{"low", "medium", "high", "xhigh", "max"}
	case strings.Contains(lower, "haiku"):
		return []string{}
	default:
		return []string{"low", "medium", "high"}
	}
}
