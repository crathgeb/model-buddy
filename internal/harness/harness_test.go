package harness

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
)

const goldenAgyModelsOutput = "\x1b[?25l⠋ Fetching available models...\r⠙ Fetching available models...\r\x1b[2K\x1b[?25h" +
	"gemini-4-neon-high            Gemini Neon (High)\n" +
	"gemini-4-neon-xhigh           Gemini Neon (XHigh)\n" +
	"gemini-4-neon-low             Gemini Neon (Low)\n" +
	"gemini-4-neon-medium          Gemini Neon (Medium)\n" +
	"gemini-4-carbon-medium        Gemini Carbon (Medium)\n" +
	"gemini-4-carbon-high          Gemini Carbon (High)\n" +
	"gemini-4-hydrogen-low         Gemini Hydrogen (Low)\n" +
	"gemini-pro-orchestrator-neon  Orchestrator (Neon)\n" +
	"claude-opus-5-5-low           Claude Opus 5.5 (Low)\n" +
	"claude-opus-5-5-high          Claude Opus 5.5 (High)\n" +
	"claude-sonnet-5-5-medium      Claude Sonnet 5.5 (Medium)\n"

const goldenAgyUsageJSON = `{
  "status": "SUCCESS",
  "command": {
    "name": "usage",
    "data": {
      "groups": [
        {
          "name": "Gemini Models",
          "description": "Models within this group: Gemini Neon, Gemini Carbon, Gemini Hydrogen, Orchestrator (Neon)",
          "buckets": [
            { "id": "gemini-weekly", "window": "weekly", "remaining_fraction": 0.4242, "reset_time": "2026-12-19T18:10:01Z" },
            { "id": "gemini-5h",     "window": "5h",     "remaining_fraction": 0.9415, "reset_time": "2026-12-19T05:44:46Z" }
          ]
        },
        {
          "name": "Claude and GPT models",
          "description": "Models within this group: Claude Opus 5.5, Claude Sonnet 5.5",
          "buckets": [
            { "id": "3p-weekly", "window": "weekly", "remaining_fraction": 1 },
            { "id": "3p-5h",     "window": "5h",     "remaining_fraction": 1 }
          ]
        }
      ]
    }
  }
}`

func testPaths(t *testing.T) store.Paths {
	t.Helper()
	base := t.TempDir()
	return store.Paths{
		ConfigDir: filepath.Join(base, "cfg"),
		StateDir:  filepath.Join(base, "state"),
	}
}

func TestParseAgyModelsAndUsageGoldenFixtures(t *testing.T) {
	models := ParseAgyModels([]byte(goldenAgyModelsOutput))
	if len(models) != 6 {
		t.Fatalf("expected 6 grouped models, got %d: %+v", len(models), models)
	}

	byID := map[string]ModelSpec{}
	for _, m := range models {
		byID[m.ID] = m
	}

	neon, ok := byID["gemini-4-neon"]
	if !ok {
		t.Fatalf("missing grouped gemini-4-neon")
	}
	if neon.Label != "Gemini Neon" {
		t.Errorf("neon.Label = %q, want 'Gemini Neon'", neon.Label)
	}
	wantEfforts := []string{"low", "medium", "high", "xhigh"}
	if !reflect.DeepEqual(neon.Efforts, wantEfforts) {
		t.Errorf("neon.Efforts = %v, want %v", neon.Efforts, wantEfforts)
	}
	if neon.RawModelIDs["high"] != "gemini-4-neon-high" || neon.RawModelIDs["xhigh"] != "gemini-4-neon-xhigh" {
		t.Errorf("unexpected neon.RawModelIDs: %+v", neon.RawModelIDs)
	}

	orch, ok := byID["gemini-pro-orchestrator-neon"]
	if !ok {
		t.Fatalf("missing standalone orchestrator model")
	}
	if orch.Label != "Orchestrator (Neon)" || len(orch.Efforts) != 0 {
		t.Errorf("unexpected orchestrator spec: %+v", orch)
	}

	fetchedAt := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	snaps, descs, err := ParseAgyUsage([]byte(goldenAgyUsageJSON), fetchedAt)
	if err != nil {
		t.Fatalf("ParseAgyUsage: %v", err)
	}
	if len(snaps) != 2 {
		t.Fatalf("expected 2 pool snapshots, got %d", len(snaps))
	}

	if snaps[0].PoolID != AgyGeminiPoolID {
		t.Errorf("snaps[0].PoolID = %q, want %q", snaps[0].PoolID, AgyGeminiPoolID)
	}
	if snaps[0].WeeklyUsedPct < 57.5 || snaps[0].WeeklyUsedPct > 57.6 {
		t.Errorf("snaps[0].WeeklyUsedPct = %.4f, want ~57.58", snaps[0].WeeklyUsedPct)
	}
	if snaps[0].Burst5hPct < 5.8 || snaps[0].Burst5hPct > 5.9 {
		t.Errorf("snaps[0].Burst5hPct = %.4f, want ~5.85", snaps[0].Burst5hPct)
	}
	if snaps[0].WeeklyResetAt == nil || snaps[0].Burst5hResetAt == nil {
		t.Errorf("expected non-nil reset timestamps on gemini pool")
	}

	// 3p pool has remaining_fraction=1 and omitted reset_time -> 0% used, nil reset_time.
	if snaps[1].PoolID != AgyClaudePoolID || snaps[1].WeeklyUsedPct != 0 || snaps[1].WeeklyResetAt != nil {
		t.Errorf("unexpected 3p pool snapshot: %+v", snaps[1])
	}

	// Dynamic pool assignment via groups[].description.
	assigned := AssignAgyModelPools(models, descs)
	for _, m := range assigned {
		if strings.HasPrefix(m.ID, "claude-") && m.PoolID != AgyClaudePoolID {
			t.Errorf("expected %s -> %s, got %s", m.ID, AgyClaudePoolID, m.PoolID)
		}
		if strings.HasPrefix(m.ID, "gemini-") && m.PoolID != AgyGeminiPoolID {
			t.Errorf("expected %s -> %s, got %s", m.ID, AgyGeminiPoolID, m.PoolID)
		}
	}

	// FormatCLIArgs prefers RawModelIDs when available.
	adapter := NewAntigravityAdapter(testPaths(t), nil)
	if got := adapter.FormatCLIArgs("gemini-4-neon", "high", assigned); !reflect.DeepEqual(got, []string{"--model", "gemini-4-neon-high"}) {
		t.Errorf("FormatCLIArgs raw = %v, want [--model gemini-4-neon-high]", got)
	}
	if got := adapter.FormatCLIArgs("custom-model", "medium", assigned); !reflect.DeepEqual(got, []string{"--model", "custom-model", "--effort", "medium"}) {
		t.Errorf("FormatCLIArgs fallback = %v, want [--model custom-model --effort medium]", got)
	}
	if got := adapter.FormatCLIArgs("gemini-pro-orchestrator-neon", "", assigned); !reflect.DeepEqual(got, []string{"--model", "gemini-pro-orchestrator-neon"}) {
		t.Errorf("FormatCLIArgs no-effort = %v", got)
	}
}

func TestAntigravitySWRCacheAndFreshBehavior(t *testing.T) {
	paths := testPaths(t)
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	inflight := store.NewInflightStore(paths)
	inflight.Now = func() time.Time { return now }

	execCalls := 0
	spawnCalls := 0
	var execErr error

	adapter := NewAntigravityAdapter(paths, inflight)
	adapter.Now = func() time.Time { return now }
	adapter.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		execCalls++
		if execErr != nil {
			return nil, execErr
		}
		return []byte(goldenAgyUsageJSON), nil
	}
	adapter.SpawnRefresh = func(harnessID string) error {
		spawnCalls++
		return nil
	}

	// Seed a reservation before FetchQuota to verify saving a newer snapshot does NOT delete it.
	seededRes, err := inflight.Add(AgyHarnessID, AgyGeminiPoolID, 15*time.Minute)
	if err != nil {
		t.Fatalf("seed reservation: %v", err)
	}

	// Seed a cache at t=100ms (after reservation created_at).
	now = now.Add(100 * time.Millisecond)
	if _, err := adapter.FetchQuota(context.Background()); err != nil {
		t.Fatalf("seed FetchQuota: %v", err)
	}
	if execCalls != 1 {
		t.Fatalf("expected 1 exec call on seed, got %d", execCalls)
	}
	if active, err := inflight.Active(); err != nil || len(active) != 1 || active[0].ID != seededRes.ID {
		t.Fatalf("expected Antigravity FetchQuota to preserve active reservation %q, got %+v (err=%v)", seededRes.ID, active, err)
	}

	// 1. age = 30s (<= 60s FreshTTL): served from cache without ExecCmd or SpawnRefresh.
	now = now.Add(30 * time.Second)
	res, err := adapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("SWR fresh: %v", err)
	}
	if !res.FromCache || res.SpawnedSWR || execCalls != 1 || spawnCalls != 0 {
		t.Fatalf("fresh cache violated: fromCache=%v spawned=%v execCalls=%d spawnCalls=%d", res.FromCache, res.SpawnedSWR, execCalls, spawnCalls)
	}

	// 2. age = 5m (60s < age <= 30m SWRWindow): returns immediately from cache + spawns _refresh.
	now = now.Add(5 * time.Minute)
	start := time.Now()
	res, err = adapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("SWR window: %v", err)
	}
	if !res.FromCache || !res.SpawnedSWR || execCalls != 1 || spawnCalls != 1 {
		t.Fatalf("SWR window violated: fromCache=%v spawned=%v execCalls=%d spawnCalls=%d", res.FromCache, res.SpawnedSWR, execCalls, spawnCalls)
	}
	if elapsed > 100*time.Millisecond {
		t.Errorf("SWR fast path took too long: %v", elapsed)
	}

	// 3. Explicit --fresh bypasses SWR and fetches synchronously.
	res, err = adapter.FetchQuotaWithMode(context.Background(), QuotaModeFresh)
	if err != nil {
		t.Fatalf("QuotaModeFresh: %v", err)
	}
	if res.FromCache || execCalls != 2 {
		t.Fatalf("expected synchronous refresh on QuotaModeFresh: fromCache=%v execCalls=%d", res.FromCache, execCalls)
	}

	// 4. age > 30m (expired) with live fetch failure -> falls back to stale cache with Stale=true + warning.
	now = now.Add(35 * time.Minute)
	execErr = errors.New("agy offline")
	res, err = adapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("expired fallback should not error: %v", err)
	}
	if !res.FromCache || len(res.Snapshots) == 0 || !res.Snapshots[0].Stale || len(res.Warnings) == 0 {
		t.Fatalf("expected stale cache fallback with warning, got %+v", res)
	}
}

func TestAntigravityConcurrentColdCacheRefreshDeduplicates(t *testing.T) {
	paths := testPaths(t)
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	inflight := store.NewInflightStore(paths)
	inflight.Now = func() time.Time { return now }

	var execCalls atomic.Int32
	adapter := NewAntigravityAdapter(paths, inflight)
	adapter.Now = func() time.Time { return now }
	adapter.SpawnRefresh = func(string) error { return nil }
	adapter.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		execCalls.Add(1)
		time.Sleep(60 * time.Millisecond)
		return []byte(goldenAgyUsageJSON), nil
	}

	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]QuotaFetchResult, workers)
	errs := make([]error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			results[idx], errs[idx] = adapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
		}(i)
	}
	close(start)
	wg.Wait()

	if got := execCalls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 agy usage --json execution across %d concurrent cold-cache callers, got %d", workers, got)
	}

	fromCacheCount := 0
	liveCount := 0
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d failed: %v", i, errs[i])
		}
		if len(results[i].Snapshots) != 2 || results[i].Snapshots[0].Stale {
			t.Fatalf("worker %d returned unexpected snapshots: %+v", i, results[i])
		}
		if results[i].FromCache {
			fromCacheCount++
		} else {
			liveCount++
		}
	}
	if liveCount != 1 || fromCacheCount != workers-1 {
		t.Fatalf("expected 1 live fetch and %d cache hits after lock re-check, got live=%d fromCache=%d", workers-1, liveCount, fromCacheCount)
	}

	// Explicit QuotaModeFresh must still invoke ExecCmd even with a warm cache.
	freshRes, err := adapter.FetchQuotaWithMode(context.Background(), QuotaModeFresh)
	if err != nil {
		t.Fatalf("QuotaModeFresh: %v", err)
	}
	if freshRes.FromCache || execCalls.Load() != 2 {
		t.Fatalf("expected QuotaModeFresh to bypass cache re-check: fromCache=%v execCalls=%d", freshRes.FromCache, execCalls.Load())
	}
}

func TestClaudeCodeDiscoveryStatuslineAndRollover(t *testing.T) {
	paths := testPaths(t)
	claudeHome, catalogDir := newClaudeHome(t, true)
	writeFile(t, filepath.Join(catalogDir, claudeCatalogName(testOrg, testAccount)), testClaudeCatalogJSON)
	settingsPath := claudeHome.ClaudeSettingsPath

	settingsJSON := `{
  "theme": "dark",
  "modelSettings": {
    "claude-opus-5-5": { "effort": "high" },
    "claude-fable-5-2": { "effort": "high" },
    "claude-sonnet-5-5": { "effort": "medium" }
  }
}`
	if err := os.WriteFile(settingsPath, []byte(settingsJSON), 0600); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}

	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	inflight := store.NewInflightStore(paths)
	inflight.Now = func() time.Time { return now }

	cc := NewClaudeCodeAdapter(paths, inflight)
	cc.ClaudeSettingsPath = settingsPath
	cc.ExtraModels = []string{"claude-custom-preview"}
	cc.Now = func() time.Time { return now }

	// Seed a reservation 100ms before statusline ingestion to verify a newer
	// statusLine redraw does NOT prematurely wipe active in-flight reservations.
	res, err := inflight.Add(ClaudeHarnessID, ClaudePoolID, 15*time.Minute)
	if err != nil {
		t.Fatalf("Add reservation: %v", err)
	}

	// Ingest Claude statusline JSON 100ms later with future resets_at.
	now = now.Add(100 * time.Millisecond)
	future5h := now.Add(3 * time.Hour).Unix()
	future7d := now.Add(72 * time.Hour).Unix()
	statuslineJSON := `{
  "model": { "id": "claude-opus-5-5-observed", "display_name": "Claude Opus" },
  "rate_limits": {
    "five_hour": { "used_percentage": 34.0, "resets_at": ` + jsonNumber(future5h) + ` },
    "seven_day": { "used_percentage": 62.5, "resets_at": ` + jsonNumber(future7d) + ` }
  }
}`
	if err := cc.IngestStatusline([]byte(statuslineJSON)); err != nil {
		t.Fatalf("IngestStatusline: %v", err)
	}

	// Verify active reservation is preserved in inflight.json after statusline ingestion.
	active, err := inflight.Active()
	if err != nil {
		t.Fatalf("Active: %v", err)
	}
	if len(active) != 1 || active[0].ID != res.ID {
		t.Fatalf("expected active reservation %q to persist across statusline ingestion, got %+v", res.ID, active)
	}

	// Explicit Release removes the reservation cleanly.
	if removed, err := inflight.Release(res.ID); err != nil || !removed {
		t.Fatalf("Release(%s) = (%v, %v), want (true, nil)", res.ID, removed, err)
	}
	if active, err := inflight.Active(); err != nil || len(active) != 0 {
		t.Fatalf("expected 0 active reservations after explicit Release, got %+v (err=%v)", active, err)
	}

	// DiscoverModels should include catalog aliases and models, modelSettings, observed_model_id, and extra_models.
	models, pools, err := cc.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels: %v", err)
	}
	if len(pools) != 1 || pools[0].ID != ClaudePoolID {
		t.Fatalf("unexpected pools: %+v", pools)
	}
	has := map[string]bool{}
	for _, m := range models {
		has[m.ID] = true
	}
	for _, want := range []string{"opus", "haiku", "claude-opus-5-5", "claude-fable-5-2", "claude-opus-5-5-observed", "claude-custom-preview"} {
		if !has[want] {
			t.Errorf("DiscoverModels missing %q (got %+v)", want, models)
		}
	}

	// Fresh FetchQuota (within 6h).
	snaps, err := cc.FetchQuota(context.Background())
	if err != nil {
		t.Fatalf("FetchQuota: %v", err)
	}
	if len(snaps) != 1 || snaps[0].Stale || snaps[0].WeeklyUsedPct != 62.5 || snaps[0].Burst5hPct != 34.0 {
		t.Fatalf("unexpected fresh snapshot: %+v", snaps)
	}

	// Advance clock by 4 hours: 5h window rolled over (3h reset passed -> 0%), weekly still active, not yet >6h stale.
	now = now.Add(4 * time.Hour)
	snaps, err = cc.FetchQuota(context.Background())
	if err != nil {
		t.Fatalf("FetchQuota after 4h: %v", err)
	}
	if snaps[0].Burst5hPct != 0 || snaps[0].Burst5hResetAt != nil {
		t.Errorf("expected expired 5h window rolled over to 0/nil, got %.1f / %v", snaps[0].Burst5hPct, snaps[0].Burst5hResetAt)
	}
	if snaps[0].WeeklyUsedPct != 62.5 || snaps[0].Stale {
		t.Errorf("expected weekly still 62.5%% and non-stale at 4h, got %+v", snaps[0])
	}

	// Advance clock by another 3 hours (total 7h > 6h): snapshot is now marked Stale=true.
	now = now.Add(3 * time.Hour)
	snaps, err = cc.FetchQuota(context.Background())
	if err != nil {
		t.Fatalf("FetchQuota after 7h: %v", err)
	}
	if !snaps[0].Stale {
		t.Errorf("expected snapshot to be stale after >6h, got Stale=false")
	}
}

func TestSetupClaudeCodeChainingBackupAndUninstall(t *testing.T) {
	paths := testPaths(t)
	tmpDir := t.TempDir()
	settingsPath := filepath.Join(tmpDir, "settings.json")

	// Create a mock upstream statusline command that reads stdin and echoes a marker + stdin length.
	upstreamScript := filepath.Join(tmpDir, "upstream.sh")
	upstreamBody := "#!/bin/sh\nbody=$(cat)\nprintf 'UPSTREAM_OK:%s\\n' \"$body\"\n"
	if err := os.WriteFile(upstreamScript, []byte(upstreamBody), 0755); err != nil {
		t.Fatalf("write upstream script: %v", err)
	}

	// Create a fake model-buddy binary stub that records stdin into a marker file so we verify the shim invokes `_shim claude-statusline`.
	shimCapture := filepath.Join(tmpDir, "shim-captured.json")
	fakeBin := filepath.Join(tmpDir, "fake-model-buddy")
	fakeBinBody := "#!/bin/sh\nif [ \"$1\" = \"_shim\" ] && [ \"$2\" = \"claude-statusline\" ]; then\n  cat > " + posixShellQuote(shimCapture) + "\nfi\n"
	if err := os.WriteFile(fakeBin, []byte(fakeBinBody), 0755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	origSettings := map[string]any{
		"unrelatedKey": "keep-me",
		"hooks":        map[string]any{"preTool": []any{"echo ok"}},
		"statusLine": map[string]any{
			"type":    "command",
			"command": upstreamScript,
		},
	}
	if err := store.AtomicWriteJSON(settingsPath, origSettings, 0600); err != nil {
		t.Fatalf("write orig settings: %v", err)
	}

	cc := NewClaudeCodeAdapter(paths, nil)
	cc.ClaudeSettingsPath = settingsPath
	cc.SelfBinary = fakeBin

	// 1. Install shim.
	res, err := cc.SetupStatusline(false)
	if err != nil {
		t.Fatalf("SetupStatusline install: %v", err)
	}
	if res.Action != "installed" || res.ChainedUpstream != upstreamScript || res.BackupPath == "" {
		t.Fatalf("unexpected install result: %+v", res)
	}

	// Verify backup file exists with original content.
	if _, err := os.Stat(res.BackupPath); err != nil {
		t.Fatalf("backup file missing: %v", err)
	}

	// Verify unrelated keys were preserved and statusLine.command points to our shim.
	var updated map[string]any
	if err := store.ReadJSON(settingsPath, &updated); err != nil {
		t.Fatalf("read updated settings: %v", err)
	}
	if updated["unrelatedKey"] != "keep-me" {
		t.Fatalf("unrelatedKey lost: %+v", updated)
	}
	if got := extractStatusLineCmd(updated); got != paths.ClaudeStatuslineShim() {
		t.Fatalf("statusLine.command = %q, want %q", got, paths.ClaudeStatuslineShim())
	}

	// 2. Execute the generated shim script with sample stdin JSON and verify BOTH telemetry capture and upstream stdout!
	samplePayload := `{"model":{"id":"claude-opus-5-5"},"rate_limits":{"five_hour":{"used_percentage":25,"resets_at":1781600400}}}`
	cmd := exec.Command(paths.ClaudeStatuslineShim())
	cmd.Stdin = strings.NewReader(samplePayload)
	outBytes, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run shim script: %v (output=%s)", err, string(outBytes))
	}
	if got := strings.TrimSpace(string(outBytes)); got != "UPSTREAM_OK:"+samplePayload {
		t.Fatalf("shim stdout = %q, want %q", got, "UPSTREAM_OK:"+samplePayload)
	}
	capturedBytes, err := os.ReadFile(shimCapture)
	if err != nil {
		t.Fatalf("read shim capture: %v", err)
	}
	if strings.TrimSpace(string(capturedBytes)) != samplePayload {
		t.Fatalf("shim did not pass exact stdin to _shim claude-statusline: got %q", string(capturedBytes))
	}

	// 3. Idempotent second install reports already_installed and preserves chained upstream.
	res2, err := cc.SetupStatusline(false)
	if err != nil {
		t.Fatalf("second SetupStatusline: %v", err)
	}
	if res2.Action != "already_installed" || res2.ChainedUpstream != upstreamScript {
		t.Fatalf("unexpected second install result: %+v", res2)
	}

	// 4. Uninstall cleanly restores original upstream statusLine.command and removes shim.
	unres, err := cc.SetupStatusline(true)
	if err != nil {
		t.Fatalf("SetupStatusline uninstall: %v", err)
	}
	if unres.Action != "uninstalled" || unres.RestoredUpstream != upstreamScript {
		t.Fatalf("unexpected uninstall result: %+v", unres)
	}
	var restored map[string]any
	if err := store.ReadJSON(settingsPath, &restored); err != nil {
		t.Fatalf("read restored settings: %v", err)
	}
	if got := extractStatusLineCmd(restored); got != upstreamScript {
		t.Fatalf("restored statusLine.command = %q, want %q", got, upstreamScript)
	}
	if restored["unrelatedKey"] != "keep-me" {
		t.Fatalf("unrelatedKey lost after uninstall")
	}
	if _, err := os.Stat(paths.ClaudeStatuslineShim()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected shim script removed after uninstall, stat err=%v", err)
	}
}

func TestClaudeCodeIsStatuslineInstalledAndQuotaWarnings(t *testing.T) {
	paths := testPaths(t)
	tmpDir := t.TempDir()
	settingsPath := filepath.Join(tmpDir, "settings.json")

	cc := NewClaudeCodeAdapter(paths, nil)
	cc.ClaudeSettingsPath = settingsPath
	cc.SelfBinary = "/usr/local/bin/model-buddy"

	// 1. Missing settings.json -> not installed, missing-telemetry warning.
	if cc.IsStatuslineInstalled() {
		t.Fatalf("expected IsStatuslineInstalled=false when settings.json does not exist")
	}
	res, err := cc.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("FetchQuotaWithMode before install: %v", err)
	}
	wantMissing := "claude-code quota telemetry missing; run 'model-buddy setup claude-code'"
	if len(res.Warnings) != 1 || res.Warnings[0] != wantMissing {
		t.Fatalf("warnings before install = %v, want [%q]", res.Warnings, wantMissing)
	}

	// 2. Unrelated upstream statusLine -> still not installed, missing-telemetry warning.
	origSettings := map[string]any{
		"statusLine": map[string]any{
			"type":    "command",
			"command": "/usr/local/bin/custom-statusline",
		},
	}
	if err := store.AtomicWriteJSON(settingsPath, origSettings, 0600); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}
	if cc.IsStatuslineInstalled() {
		t.Fatalf("expected IsStatuslineInstalled=false with unrelated statusLine command")
	}
	res, err = cc.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("FetchQuotaWithMode with unrelated statusLine: %v", err)
	}
	if len(res.Warnings) != 1 || res.Warnings[0] != wantMissing {
		t.Fatalf("warnings with unrelated statusLine = %v, want [%q]", res.Warnings, wantMissing)
	}

	// 3. After SetupStatusline(false) -> installed=true, waiting-for-prompt warning.
	setupRes, err := cc.SetupStatusline(false)
	if err != nil {
		t.Fatalf("SetupStatusline(false): %v", err)
	}
	if setupRes.Action != "installed" {
		t.Fatalf("setup action = %q, want installed", setupRes.Action)
	}
	if !cc.IsStatuslineInstalled() {
		t.Fatalf("expected IsStatuslineInstalled=true after SetupStatusline(false)")
	}
	res, err = cc.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("FetchQuotaWithMode after install: %v", err)
	}
	wantInstalled := "claude-code telemetry shim installed; run any Claude Code prompt to record live quota"
	if len(res.Warnings) != 1 || res.Warnings[0] != wantInstalled {
		t.Fatalf("warnings after install = %v, want [%q]", res.Warnings, wantInstalled)
	}

	// 4. After SetupStatusline(true) -> installed=false, warning reverts to missing-telemetry.
	unRes, err := cc.SetupStatusline(true)
	if err != nil {
		t.Fatalf("SetupStatusline(true): %v", err)
	}
	if unRes.Action != "uninstalled" {
		t.Fatalf("uninstall action = %q, want uninstalled", unRes.Action)
	}
	if cc.IsStatuslineInstalled() {
		t.Fatalf("expected IsStatuslineInstalled=false after SetupStatusline(true)")
	}
	res, err = cc.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("FetchQuotaWithMode after uninstall: %v", err)
	}
	if len(res.Warnings) != 1 || res.Warnings[0] != wantMissing {
		t.Fatalf("warnings after uninstall = %v, want [%q]", res.Warnings, wantMissing)
	}
}

func jsonNumber(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
