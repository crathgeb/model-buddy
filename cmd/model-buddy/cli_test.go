package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/engine"
	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/store"
	"github.com/crathgeb/model-buddy/internal/sysone"
)

type mockCLIAgyAdapter struct {
	*harness.AntigravityAdapter
	fetchCount *atomic.Int32
}

func (m *mockCLIAgyAdapter) FetchQuota(ctx context.Context) ([]harness.PoolSnapshot, error) {
	if m.fetchCount != nil {
		m.fetchCount.Add(1)
	}
	return m.AntigravityAdapter.FetchQuota(ctx)
}

func newTestCLIDeps(t *testing.T, now time.Time, agyUsageJSON string, fetchCounter *atomic.Int32) cliDeps {
	t.Helper()
	base := t.TempDir()
	paths := store.Paths{
		ConfigDir: filepath.Join(base, "cfg"),
		StateDir:  filepath.Join(base, "state"),
	}
	return cliDeps{
		paths: paths,
		now:   func() time.Time { return now },
		registryFactory: func(p store.Paths, inflight *store.InflightStore, cfg *config.Config) *harness.Registry {
			cc := harness.NewClaudeCodeAdapter(p, inflight)
			cc.Now = func() time.Time { return now }
			cc.ClaudeSettingsPath = filepath.Join(base, "missing-claude-settings.json")

			agy := harness.NewAntigravityAdapter(p, inflight)
			agy.Now = func() time.Time { return now }
			agy.SpawnRefresh = func(string) error { return nil }
			agy.ExecCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if len(args) > 0 && args[0] == "models" {
					return []byte("gemini-4-neon-high Gemini Neon (High)\ngemini-4-carbon-medium Gemini Carbon (Medium)\ngemini-4-hydrogen-low Gemini Hydrogen (Low)\nclaude-opus-5-5-high Claude Opus 5.5 (High)\n"), nil
				}
				return []byte(agyUsageJSON), nil
			}
			if cfg != nil {
				cc.ExtraModels = cfg.ExtraModelsFor(harness.ClaudeHarnessID)
				agy.ExtraModels = cfg.ExtraModelsFor(harness.AgyHarnessID)
			}
			return harness.NewRegistry(cc, &mockCLIAgyAdapter{AntigravityAdapter: agy, fetchCount: fetchCounter})
		},
	}
}

// fixtureConfig is the default config with saved lane models, as an existing
// user would have. Model names belong in test fixtures only.
func fixtureConfig() *config.Config {
	cfg := config.Default()
	lanes := map[string][]config.Fallback{
		"hard": {
			{Harness: "claude-code", Model: "opus", Effort: "high"},
			{Harness: "antigravity", Model: "gemini-4-neon", Effort: "high"},
			{Harness: "antigravity", Model: "claude-opus-5-5", Effort: "high"},
		},
		"everyday": {
			{Harness: "claude-code", Model: "sonnet", Effort: "medium"},
			{Harness: "antigravity", Model: "gemini-4-carbon", Effort: "medium"},
			{Harness: "antigravity", Model: "claude-sonnet-5-5", Effort: "medium"},
		},
		"quick": {
			{Harness: "antigravity", Model: "gemini-4-hydrogen", Effort: "low"},
			{Harness: "claude-code", Model: "haiku", Effort: ""},
		},
	}
	for i := range cfg.Lanes {
		cfg.Lanes[i].Fallbacks = lanes[cfg.Lanes[i].ID]
	}
	return cfg
}

const sampleAgyUsage = `{
  "status": "SUCCESS",
  "command": {
    "name": "usage",
    "data": {
      "groups": [
        {
          "name": "Gemini Models",
          "description": "Models within this group: Gemini Neon, Gemini Carbon, Gemini Hydrogen",
          "buckets": [
            { "id": "gemini-weekly", "window": "weekly", "remaining_fraction": 0.80, "reset_time": "2026-12-22T00:00:00Z" },
            { "id": "gemini-5h",     "window": "5h",     "remaining_fraction": 0.90, "reset_time": "2026-12-19T00:00:00Z" }
          ]
        },
        {
          "name": "Claude and GPT models",
          "description": "Models within this group: Claude Opus 5.5",
          "buckets": [
            { "id": "3p-weekly", "window": "weekly", "remaining_fraction": 1.0 },
            { "id": "3p-5h",     "window": "5h",     "remaining_fraction": 1.0 }
          ]
        }
      ]
    }
  }
}`

func TestCLIPickFormatsConflictsStdinCapAndExitCodes(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	deps := newTestCLIDeps(t, now, sampleAgyUsage, nil)
	if err := config.Save(deps.paths.ConfigFile(), fixtureConfig()); err != nil {
		t.Fatalf("save config: %v", err)
	}

	// Seed Claude usage as hot (80%, 3.5d left) so pick steps to antigravity gemini-4-neon-high.
	reset := now.Add(84 * time.Hour)
	_ = harness.SaveUsageCache(deps.paths, harness.UsageCache{
		HarnessID: harness.ClaudeHarnessID,
		FetchedAt: now.Add(-1 * time.Minute),
		Pools: []harness.PoolSnapshot{{
			HarnessID:     harness.ClaudeHarnessID,
			PoolID:        harness.ClaudePoolID,
			PoolLabel:     harness.ClaudePoolLabel,
			WeeklyUsedPct: 80,
			WeeklyResetAt: &reset,
			Burst5hPct:    10,
			FetchedAt:     now.Add(-1 * time.Minute),
			Source:        harness.ClaudeSourceShim,
		}},
	})
	_ = harness.SaveModelCatalog(deps.paths, harness.AgyHarnessID, now, []harness.ModelSpec{
		{
			ID:          "gemini-4-neon",
			Label:       "Gemini Neon",
			PoolID:      harness.AgyGeminiPoolID,
			Efforts:     []string{"high"},
			RawModelIDs: map[string]string{"high": "gemini-4-neon-high"},
		},
		{
			ID:          "claude-opus-5-5",
			Label:       "Claude Opus 5.5",
			PoolID:      harness.AgyClaudePoolID,
			Efforts:     []string{"high"},
			RawModelIDs: map[string]string{"high": "claude-opus-5-5-high"},
		},
	}, nil)

	// 1. --json output with --reserve includes command argv and reservation_id.
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"pick", "--prompt", "Debug a race condition in auth middleware", "--reserve", "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("pick --json exit=%d stderr=%s", code, stderr.String())
	}
	var res engine.PickResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal PickResult: %v (raw=%s)", err, stdout.String())
	}
	if res.Harness != "antigravity" || res.Model != "gemini-4-neon" || !res.Reserved || res.ReservationID == "" {
		t.Fatalf("unexpected pick result: %+v", res)
	}
	wantCmd := []string{"agy", "--model", "gemini-4-neon-high"}
	if !reflect.DeepEqual(res.Command, wantCmd) {
		t.Fatalf("command = %v, want %v", res.Command, wantCmd)
	}

	// 2. --format env outputs POSIX single-quoted KEY='VALUE' lines.
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"pick", "--lane", "hard", "--format", "env"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("pick --format env exit=%d stderr=%s", code, stderr.String())
	}
	envOut := stdout.String()
	for _, wantLine := range []string{
		"MODEL_BUDDY_HARNESS='antigravity'",
		"MODEL_BUDDY_MODEL='gemini-4-neon'",
		"MODEL_BUDDY_EFFORT='high'",
		"MODEL_BUDDY_LANE='hard'",
		"MODEL_BUDDY_QUOTA_POOL='agy-gemini'",
		"MODEL_BUDDY_CLI_FLAGS='--model gemini-4-neon-high'",
		"MODEL_BUDDY_COMMAND='agy --model gemini-4-neon-high'",
	} {
		if !strings.Contains(envOut, wantLine) {
			t.Errorf("--format env missing %q in:\n%s", wantLine, envOut)
		}
	}

	// 3. --format flags outputs space-separated flags.
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"pick", "--lane", "hard", "--format", "flags"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || strings.TrimSpace(stdout.String()) != "--model gemini-4-neon-high" {
		t.Fatalf("--format flags exit=%d out=%q stderr=%s", code, stdout.String(), stderr.String())
	}

	// 4. --format text outputs human-readable summary.
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"pick", "--lane", "hard", "--format", "text"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || !strings.Contains(stdout.String(), "Harness: antigravity") {
		t.Fatalf("--format text exit=%d out=%q", code, stdout.String())
	}

	// 5. Conflicting --json and --format text exits 2.
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"pick", "--lane", "hard", "--json", "--format", "text"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitUsage {
		t.Fatalf("conflicting --json + --format text exit=%d, want 2", code)
	}

	// 6. Unknown --harness exits 2; unknown --lane exits 2; invalid --ttl exits 2.
	for _, badArgs := range [][]string{
		{"pick", "--lane", "hard", "--harness", "bogus"},
		{"pick", "--lane", "bogus"},
		{"pick", "--lane", "hard", "--ttl", "-5m"},
		{"pick", "--lane", "hard", "--ttl", "notadur"},
	} {
		stdout.Reset()
		stderr.Reset()
		if got := runCLI(badArgs, strings.NewReader(""), &stdout, &stderr, deps); got != exitUsage {
			t.Errorf("args %v exit=%d, want 2 (stderr=%s)", badArgs, got, stderr.String())
		}
	}

	// 7. Filtering out all candidates via --exclude exits 3 (never forced fallback).
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"pick", "--lane", "hard", "--exclude", "claude-code", "--exclude", "antigravity", "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitNoChoice {
		t.Fatalf("all excluded exit=%d, want 3 (stderr=%s)", code, stderr.String())
	}

	// 8. --prompt - reads stdin and enforces 64 KiB cap with warning.
	oversized := "debug deadlock " + strings.Repeat("a", maxStdinPromptBytes+1024)
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"pick", "--prompt", "-", "--json"}, strings.NewReader(oversized), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("pick --prompt - exit=%d stderr=%s", code, stderr.String())
	}
	var stdinRes engine.PickResult
	if err := json.Unmarshal(stdout.Bytes(), &stdinRes); err != nil {
		t.Fatalf("unmarshal stdin pick: %v", err)
	}
	if stdinRes.Lane != "hard" {
		t.Errorf("expected hard lane from stdin prompt, got %q", stdinRes.Lane)
	}
	foundTruncWarn := false
	for _, w := range stdinRes.Warnings {
		if strings.Contains(w, "64 KiB") {
			foundTruncWarn = true
		}
	}
	if !foundTruncWarn {
		t.Errorf("expected 64 KiB truncation warning, got %v", stdinRes.Warnings)
	}
}

func TestCLIRecordReleaseRefreshDedupShimAndStatusDrift(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	var fetches atomic.Int32
	deps := newTestCLIDeps(t, now, sampleAgyUsage, &fetches)

	// 1. record + idempotent release.
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"record", "--harness", "claude-code", "--pool", "claude-main", "--ttl", "5m", "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("record exit=%d stderr=%s", code, stderr.String())
	}
	var rec map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &rec); err != nil {
		t.Fatalf("unmarshal record: %v", err)
	}
	resID, _ := rec["reservation_id"].(string)
	if resID == "" {
		t.Fatalf("missing reservation_id: %+v", rec)
	}

	// Release existing ID -> exit 0, released=true.
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"release", resID, "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || !strings.Contains(stdout.String(), `"released": true`) {
		t.Fatalf("first release exit=%d out=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	// Release again -> idempotent exit 0, released=false.
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"release", resID, "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || !strings.Contains(stdout.String(), `"released": false`) {
		t.Fatalf("second release exit=%d out=%s", code, stdout.String())
	}

	// 2. _refresh non-blocking flock deduplication.
	releaseLock, acquired, err := store.TryFileLock(deps.paths.RefreshLockFile(harness.AgyHarnessID))
	if err != nil || !acquired {
		t.Fatalf("TryFileLock setup failed: acquired=%v err=%v", acquired, err)
	}
	stderr.Reset()
	code = runCLI([]string{"_refresh", "--harness", "antigravity"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || fetches.Load() != 0 {
		t.Fatalf("locked _refresh should exit 0 without calling FetchQuota: code=%d fetches=%d stderr=%s", code, fetches.Load(), stderr.String())
	}
	_ = releaseLock()

	// Seed a reservation before _refresh to verify refresh does NOT delete active reservations.
	inflight := store.NewInflightStore(deps.paths)
	inflight.Now = func() time.Time { return now.Add(-100 * time.Millisecond) }
	agyRes, err := inflight.Add(harness.AgyHarnessID, harness.AgyGeminiPoolID, 15*time.Minute)
	if err != nil {
		t.Fatalf("seed reservation: %v", err)
	}

	// Now unlocked _refresh runs FetchQuota, writes cache, and preserves the active reservation.
	stderr.Reset()
	code = runCLI([]string{"_refresh", "--harness", "antigravity"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || fetches.Load() != 1 {
		t.Fatalf("unlocked _refresh code=%d fetches=%d stderr=%s", code, fetches.Load(), stderr.String())
	}
	inflight.Now = func() time.Time { return now }
	active, _ := inflight.Active()
	if len(active) != 1 || active[0].ID != agyRes.ID {
		t.Fatalf("expected _refresh to preserve active reservation %q, got %+v", agyRes.ID, active)
	}

	// 3. _shim claude-statusline writes usage/claude-code.json and preserves active Claude reservations.
	inflight.Now = func() time.Time { return now.Add(-100 * time.Millisecond) }
	claudeRes, err := inflight.Add(harness.ClaudeHarnessID, harness.ClaudePoolID, 15*time.Minute)
	if err != nil {
		t.Fatalf("seed claude reservation: %v", err)
	}
	shimInput := `{"model":{"id":"claude-opus-5-5"},"rate_limits":{"five_hour":{"used_percentage":15,"resets_at":1797640000},"seven_day":{"used_percentage":25,"resets_at":1798000000}}}`
	stderr.Reset()
	code = runCLI([]string{"_shim", "claude-statusline"}, strings.NewReader(shimInput), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("_shim claude-statusline exit=%d stderr=%s", code, stderr.String())
	}
	inflight.Now = func() time.Time { return now }
	active, _ = inflight.Active()
	if len(active) != 2 {
		t.Fatalf("expected _shim claude-statusline to preserve both active reservations (agy=%s, claude=%s), got %+v", agyRes.ID, claudeRes.ID, active)
	}
	// Clean up via CLI release.
	for _, id := range []string{agyRes.ID, claudeRes.ID} {
		stdout.Reset()
		stderr.Reset()
		if code := runCLI([]string{"release", id, "--json"}, strings.NewReader(""), &stdout, &stderr, deps); code != exitOK || !strings.Contains(stdout.String(), `"released": true`) {
			t.Fatalf("release %s exit=%d out=%s stderr=%s", id, code, stdout.String(), stderr.String())
		}
	}

	// 4. status --json flags live-catalog model drift warnings.
	if err := config.Save(deps.paths.ConfigFile(), fixtureConfig()); err != nil {
		t.Fatalf("save config: %v", err)
	}
	_ = harness.SaveModelCatalog(deps.paths, harness.AgyHarnessID, now, []harness.ModelSpec{
		{ID: "gemini-4-hydrogen", Label: "Gemini Hydrogen", PoolID: harness.AgyGeminiPoolID},
	}, nil)
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"status", "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("status --json exit=%d stderr=%s", code, stderr.String())
	}
	var st statusOutput
	if err := json.Unmarshal(stdout.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal status: %v", err)
	}
	foundDrift := false
	for _, w := range st.Warnings {
		if strings.Contains(w, "gemini-4-neon") {
			foundDrift = true
		}
	}
	if !foundDrift {
		t.Errorf("expected status --json to report catalog drift warning for gemini-4-neon, got warnings=%v", st.Warnings)
	}

	// 5. setup claude-code --settings <temp> + --uninstall via CLI.
	tmpSettings := filepath.Join(t.TempDir(), "settings.json")
	_ = os.WriteFile(tmpSettings, []byte(`{"statusLine":{"type":"command","command":"echo hi"}}`), 0600)
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"setup", "claude-code", "--settings", tmpSettings, "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || !strings.Contains(stdout.String(), `"action": "installed"`) {
		t.Fatalf("setup claude-code exit=%d out=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"setup", "claude-code", "--settings", tmpSettings, "--uninstall", "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || !strings.Contains(stdout.String(), `"action": "uninstalled"`) {
		t.Fatalf("setup claude-code --uninstall exit=%d out=%s stderr=%s", code, stdout.String(), stderr.String())
	}
}

func TestCLIUISubcommandUsageAndValidation(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	deps := newTestCLIDeps(t, now, sampleAgyUsage, nil)

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"help"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || !strings.Contains(stdout.String(), "model-buddy ui") {
		t.Fatalf("expected help output to document model-buddy ui; code=%d out=%s", code, stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"ui", "--port", "-1"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitUsage {
		t.Fatalf("expected invalid --port to exit %d, got %d (stderr=%s)", exitUsage, code, stderr.String())
	}
}

func TestCLISetupSystemOneLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	deps := newTestCLIDeps(t, now, sampleAgyUsage, nil)

	healthy := false
	deps.sysOneFactory = func(paths store.Paths) *sysone.Manager {
		mgr := sysone.NewManager(paths)
		mgr.Now = deps.now
		mgr.HealthTimeout = 100 * time.Millisecond
		mgr.InstallHealthTimeout = 1 * time.Second
		mgr.HealthPollInterval = 10 * time.Millisecond
		mgr.LookPath = func(file string) (string, error) { return "/usr/bin/" + file, nil }
		mgr.ExecCmd = func(_ context.Context, _ string, _ []string, _ string, _ ...string) ([]byte, error) {
			return []byte("ok"), nil
		}
		mgr.StartDaemon = func(dir, scriptPath, logPath string, env []string) (sysone.DaemonHandle, error) {
			healthy = true
			return sysone.DaemonHandle{PID: 54321}, nil
		}
		mgr.ProcessAlive = func(int) bool { return healthy }
		mgr.StopProcess = func(int) error {
			healthy = false
			return nil
		}
		mgr.ProbeEndpoint = func(_ context.Context, endpoint string) bool {
			if strings.Contains(endpoint, ":8009") {
				return healthy
			}
			return true
		}
		return mgr
	}

	cfgPath := filepath.Join(t.TempDir(), "custom-config.yaml")

	// Seed a legacy config with timeout_ms: 2500 to verify local model install bumps it to 6000.
	legacyCfg := config.Default()
	legacyCfg.Classifier.SystemOne.TimeoutMS = 2500
	if err := config.Save(cfgPath, legacyCfg); err != nil {
		t.Fatalf("seed legacy config: %v", err)
	}

	var stdout, stderr bytes.Buffer

	// 1. Usage text mentions setup system-one.
	code := runCLI([]string{"help"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || !strings.Contains(stdout.String(), "system-one") {
		t.Fatalf("help should document setup system-one; code=%d out=%s", code, stdout.String())
	}

	// 2. Install local model kev with flags after positional <id>.
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"setup", "system-one", "kev", "--config", cfgPath, "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("setup system-one kev exit=%d stderr=%s", code, stderr.String())
	}
	var instOut struct {
		Action   string                `json:"action"`
		Model    string                `json:"model"`
		Endpoint string                `json:"endpoint"`
		Status   sysone.StatusSnapshot `json:"status"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &instOut); err != nil {
		t.Fatalf("decode install json: %v (out=%s)", err, stdout.String())
	}
	if instOut.Action != "installed" || instOut.Model != "kev" || instOut.Endpoint != "http://127.0.0.1:8009/v1/systemone" || instOut.Status.Active != "kev" {
		t.Fatalf("unexpected install output: %+v", instOut)
	}
	if len(instOut.Status.Models) != 3 || instOut.Status.Models[0].ID != "kev" {
		t.Fatalf("expected 3-model catalog with kev first, got %+v", instOut.Status.Models)
	}
	if _, err := os.Stat(filepath.Join(deps.paths.SystemOneDir("kev"), "manifest.json")); err != nil {
		t.Fatalf("expected manifest.json on disk: %v", err)
	}
	afterLocalCfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config after kev install: %v", err)
	}
	if afterLocalCfg.Classifier.SystemOne.TimeoutMS != config.DefaultSystemOneTimeoutMS {
		t.Fatalf("expected legacy timeout_ms 2500 to be bumped to %d on local install, got %d", config.DefaultSystemOneTimeoutMS, afterLocalCfg.Classifier.SystemOne.TimeoutMS)
	}

	// Re-installing with a custom timeout >= DefaultSystemOneTimeoutMS must preserve it.
	afterLocalCfg.Classifier.SystemOne.TimeoutMS = 8500
	if err := config.Save(cfgPath, afterLocalCfg); err != nil {
		t.Fatalf("save custom timeout config: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"setup", "system-one", "kev", "--config", cfgPath, "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("reinstall kev exit=%d stderr=%s", code, stderr.String())
	}
	preservedCfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config after reinstall: %v", err)
	}
	if preservedCfg.Classifier.SystemOne.TimeoutMS != 8500 {
		t.Fatalf("expected custom timeout_ms 8500 preserved, got %d", preservedCfg.Classifier.SystemOne.TimeoutMS)
	}

	// 2b. Simulate daemon stopped -> `setup system-one kev --start` restarts it cleanly.
	healthy = false
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"setup", "system-one", "kev", "--start", "--config", cfgPath, "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || !healthy || !strings.Contains(stdout.String(), `"action": "started"`) {
		t.Fatalf("setup system-one kev --start exit=%d healthy=%v out=%s stderr=%s", code, healthy, stdout.String(), stderr.String())
	}

	// 3. Configure hosted jev-api with --api-key-env and --endpoint (does not bump legacy 500ms).
	hostedSeedCfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config before jev-api setup: %v", err)
	}
	hostedSeedCfg.Classifier.SystemOne.TimeoutMS = 500
	if err := config.Save(cfgPath, hostedSeedCfg); err != nil {
		t.Fatalf("save config before jev-api setup: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{
		"setup", "system-one", "jev-api",
		"--api-key-env", "MY_SYS_ONE_KEY",
		"--endpoint", "https://api.typesafe.ai/v1/systemone",
		"--config", cfgPath,
		"--json",
	}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("setup system-one jev-api exit=%d stderr=%s", code, stderr.String())
	}
	loadedCfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if loadedCfg.Classifier.SystemOne.ActiveModel != "jev-api" || loadedCfg.Classifier.SystemOne.APIKeyEnv != "MY_SYS_ONE_KEY" {
		t.Fatalf("unexpected config after jev-api setup: %+v", loadedCfg.Classifier.SystemOne)
	}
	if loadedCfg.Classifier.SystemOne.TimeoutMS != 500 {
		t.Fatalf("hosted jev-api install should not bump timeout_ms 500, got %d", loadedCfg.Classifier.SystemOne.TimeoutMS)
	}

	// 4. Remove jev-api clears active model in config.yaml and deletes files.
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"setup", "system-one", "jev-api", "--remove", "--config", cfgPath, "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("setup system-one jev-api --remove exit=%d stderr=%s", code, stderr.String())
	}
	loadedCfg, err = config.Load(cfgPath)
	if err != nil {
		t.Fatalf("load config after remove: %v", err)
	}
	if loadedCfg.Classifier.SystemOne.ActiveModel != "" {
		t.Fatalf("expected active_model cleared after remove, got %q", loadedCfg.Classifier.SystemOne.ActiveModel)
	}
	if _, statErr := os.Stat(deps.paths.SystemOneDir("jev-api")); !os.IsNotExist(statErr) {
		t.Fatalf("expected jev-api dir removed, stat err=%v", statErr)
	}

	// 5. Unknown or removed model ID (including laya-onnx) exits with exitUsage (2).
	for _, unknownID := range []string{"does-not-exist", "laya-onnx"} {
		stdout.Reset()
		stderr.Reset()
		code = runCLI([]string{"setup", "system-one", unknownID, "--config", cfgPath}, strings.NewReader(""), &stdout, &stderr, deps)
		if code != exitUsage {
			t.Fatalf("expected exit %d for unknown system-one model %q, got %d", exitUsage, unknownID, code)
		}
	}
}

func TestCLIPickClassifierEndToEndAndGuaranteedDegradation(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	deps := newTestCLIDeps(t, now, sampleAgyUsage, nil)

	// 1. Live System One server succeeds with canonical TypeSafe response and returns classifier: "system_one".
	mockSysOne := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"kev","answers":{"lane":{"type":"choice","choice":"hard","confidence":0.95,"answer_confidence":0.95}}}`))
	}))
	defer mockSysOne.Close()

	cfgLive := config.Default()
	cfgLive.Classifier.Mode = "system_one"
	cfgLive.Classifier.SystemOne = config.SystemOneConfig{
		ActiveModel: "kev",
		Endpoint:    mockSysOne.URL + "/v1/systemone",
		TimeoutMS:   500,
	}
	cfgLivePath := filepath.Join(t.TempDir(), "live-sysone.yaml")
	if err := config.Save(cfgLivePath, cfgLive); err != nil {
		t.Fatalf("save cfgLive: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"pick", "--config", cfgLivePath, "--prompt", "untangle gnarly subsystem", "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("pick live system_one exit=%d stderr=%s", code, stderr.String())
	}
	var liveRes engine.PickResult
	if err := json.Unmarshal(stdout.Bytes(), &liveRes); err != nil {
		t.Fatalf("decode liveRes: %v", err)
	}
	if liveRes.Classifier != "system_one" || liveRes.Lane != "hard" || liveRes.ClassifierFallbackReason != "" {
		t.Fatalf("unexpected live system_one pick result: %+v", liveRes)
	}

	// 2. Unreachable System One server degrades cleanly to Fast Rules without failing pick.
	mockSysOne.Close()
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"pick", "--config", cfgLivePath, "--prompt", "Debug race condition in OAuth token refresh", "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("pick unreachable system_one must NOT fail; exit=%d stderr=%s", code, stderr.String())
	}
	var degSysOne engine.PickResult
	if err := json.Unmarshal(stdout.Bytes(), &degSysOne); err != nil {
		t.Fatalf("decode degSysOne: %v", err)
	}
	if degSysOne.Classifier != "deterministic" || degSysOne.Lane != "hard" || degSysOne.ClassifierFallbackReason == "" {
		t.Fatalf("expected deterministic fallback with reason, got %+v", degSysOne)
	}
	degSysOneWarns := strings.Join(degSysOne.Warnings, "\n")
	if !strings.Contains(degSysOneWarns, "model-buddy setup system-one kev --start") {
		t.Fatalf("expected actionable local start hint in warnings on connection refused, got %v", degSysOne.Warnings)
	}

	// 3. Misconfigured Harness LLM classifier degrades cleanly to Fast Rules without failing pick.
	cfgBadLLM := config.Default()
	cfgBadLLM.Classifier.Mode = "llm"
	cfgBadLLM.Classifier.LLM = config.LLMConfig{
		Harness:   "nonexistent-harness",
		Model:     "missing-model",
		TimeoutMS: 200,
	}
	cfgBadLLMPath := filepath.Join(t.TempDir(), "bad-llm.yaml")
	if err := config.Save(cfgBadLLMPath, cfgBadLLM); err != nil {
		t.Fatalf("save cfgBadLLM: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"pick", "--config", cfgBadLLMPath, "--prompt", "Fix typo in readme docs", "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("pick misconfigured llm must NOT fail; exit=%d stderr=%s", code, stderr.String())
	}
	var degLLM engine.PickResult
	if err := json.Unmarshal(stdout.Bytes(), &degLLM); err != nil {
		t.Fatalf("decode degLLM: %v", err)
	}
	if degLLM.Classifier != "deterministic" || degLLM.Lane != "quick" || degLLM.ClassifierFallbackReason == "" {
		t.Fatalf("expected deterministic fallback for bad llm, got %+v", degLLM)
	}
}

func TestCLIConfigReadErrorVsInvalidConfigExitCodes(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	deps := newTestCLIDeps(t, now, sampleAgyUsage, nil)

	dir := t.TempDir()
	// Passing a directory as --config triggers an OS read I/O error (EISDIR) reliably on all platforms.
	unreadablePath := dir

	badYAMLPath := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(badYAMLPath, []byte(":::not: [valid: yaml"), 0600); err != nil {
		t.Fatalf("write bad yaml: %v", err)
	}

	badSchemaPath := filepath.Join(dir, "bad-schema.yaml")
	if err := os.WriteFile(badSchemaPath, []byte("schema_version: 1\nquota_policy: bogus\n"), 0600); err != nil {
		t.Fatalf("write bad schema: %v", err)
	}

	commands := []struct {
		name string
		args func(cfgPath string) []string
	}{
		{
			name: "pick",
			args: func(p string) []string { return []string{"pick", "--lane", "hard", "--config", p, "--json"} },
		},
		{
			name: "status",
			args: func(p string) []string { return []string{"status", "--config", p, "--json"} },
		},
		{
			name: "setup_system_one",
			args: func(p string) []string { return []string{"setup", "system-one", "kev", "--config", p, "--json"} },
		},
		{
			name: "ui",
			args: func(p string) []string { return []string{"ui", "--no-open", "--config", p} },
		},
	}

	for _, cmd := range commands {
		t.Run(cmd.name+"_read_error_exits_1", func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runCLI(cmd.args(unreadablePath), strings.NewReader(""), &stdout, &stderr, deps)
			if code != exitRuntime {
				t.Fatalf("%s with config read I/O error exit=%d, want %d (stderr=%s)", cmd.name, code, exitRuntime, stderr.String())
			}
		})
		t.Run(cmd.name+"_bad_yaml_exits_2", func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runCLI(cmd.args(badYAMLPath), strings.NewReader(""), &stdout, &stderr, deps)
			if code != exitUsage {
				t.Fatalf("%s with invalid YAML exit=%d, want %d (stderr=%s)", cmd.name, code, exitUsage, stderr.String())
			}
		})
		t.Run(cmd.name+"_bad_schema_exits_2", func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runCLI(cmd.args(badSchemaPath), strings.NewReader(""), &stdout, &stderr, deps)
			if code != exitUsage {
				t.Fatalf("%s with invalid config schema exit=%d, want %d (stderr=%s)", cmd.name, code, exitUsage, stderr.String())
			}
		})
	}
}

func TestCLIVersionCommandAndFlags(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	deps := newTestCLIDeps(t, now, sampleAgyUsage, nil)

	origVersion, origCommit, origBuildDate, origReadBuildInfo := version, commit, buildDate, readBuildInfo
	t.Cleanup(func() {
		version = origVersion
		commit = origCommit
		buildDate = origBuildDate
		readBuildInfo = origReadBuildInfo
	})

	// 1. Default built-in version must be 0.3.0, and help lists `model-buddy version [--json]`.
	if origVersion != "0.3.0" {
		t.Fatalf("default package version = %q, want 0.3.0", origVersion)
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"help"}, strings.NewReader(""), &stdout, &stderr, deps); code != exitOK || !strings.Contains(stdout.String(), "model-buddy version [--json]") {
		t.Fatalf("expected help output to list model-buddy version [--json]; code=%d out=%s", code, stdout.String())
	}

	// 2. Without ldflags commit/buildDate or vcs.revision: plain output and omitempty JSON.
	version = "0.3.0"
	commit = ""
	buildDate = ""
	readBuildInfo = func() (*debug.BuildInfo, bool) { return nil, false }

	for _, args := range [][]string{{"version"}, {"--version"}, {"-v"}} {
		stdout.Reset()
		stderr.Reset()
		code := runCLI(args, strings.NewReader(""), &stdout, &stderr, deps)
		if code != exitOK || stdout.String() != "model-buddy 0.3.0\n" {
			t.Fatalf("args %v code=%d out=%q stderr=%q, want %q", args, code, stdout.String(), stderr.String(), "model-buddy 0.3.0\n")
		}
	}

	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"version", "--json"}, strings.NewReader(""), &stdout, &stderr, deps); code != exitOK {
		t.Fatalf("version --json exit=%d stderr=%s", code, stderr.String())
	}
	var plainMap map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &plainMap); err != nil {
		t.Fatalf("unmarshal version --json: %v", err)
	}
	if plainMap["version"] != "0.3.0" {
		t.Fatalf("json version = %v, want 0.3.0", plainMap["version"])
	}
	if _, hasCommit := plainMap["commit"]; hasCommit {
		t.Fatalf("expected empty commit to be omitted in JSON, got %v", plainMap)
	}
	if _, hasBuildDate := plainMap["build_date"]; hasBuildDate {
		t.Fatalf("expected empty build_date to be omitted in JSON, got %v", plainMap)
	}

	// 3. Fallback to runtime/debug.ReadBuildInfo() vcs.revision short SHA when commit is empty.
	readBuildInfo = func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{
			Settings: []debug.BuildSetting{
				{Key: "vcs", Value: "git"},
				{Key: "vcs.revision", Value: "2f71d69abcdef0123456789abcdef01234567890"},
			},
		}, true
	}
	for _, args := range [][]string{{"version"}, {"--version"}, {"-v"}} {
		stdout.Reset()
		stderr.Reset()
		code := runCLI(args, strings.NewReader(""), &stdout, &stderr, deps)
		if code != exitOK || stdout.String() != "model-buddy 0.3.0 (2f71d69)\n" {
			t.Fatalf("args %v with vcs.revision fallback code=%d out=%q", args, code, stdout.String())
		}
	}

	// 4. Explicit ldflags values override vcs.revision and populate JSON fields.
	commit = "abc1234"
	buildDate = "2026-12-19T14:40:00Z"
	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"--version"}, strings.NewReader(""), &stdout, &stderr, deps); code != exitOK || stdout.String() != "model-buddy 0.3.0 (abc1234)\n" {
		t.Fatalf("--version with ldflags commit code=%d out=%q", code, stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"version", "--json"}, strings.NewReader(""), &stdout, &stderr, deps); code != exitOK {
		t.Fatalf("version --json with ldflags exit=%d stderr=%s", code, stderr.String())
	}
	var fullOut versionOutput
	if err := json.Unmarshal(stdout.Bytes(), &fullOut); err != nil {
		t.Fatalf("unmarshal full version --json: %v", err)
	}
	if fullOut.Version != "0.3.0" || fullOut.Commit != "abc1234" || fullOut.BuildDate != "2026-12-19T14:40:00Z" {
		t.Fatalf("unexpected version --json output: %+v", fullOut)
	}

	// 5. Invalid flags or unexpected positional args exit 2.
	for _, badArgs := range [][]string{
		{"version", "--bogus"},
		{"version", "extra"},
		{"--version", "extra"},
		{"-v", "extra"},
	} {
		stdout.Reset()
		stderr.Reset()
		if got := runCLI(badArgs, strings.NewReader(""), &stdout, &stderr, deps); got != exitUsage {
			t.Errorf("args %v exit=%d, want %d", badArgs, got, exitUsage)
		}
	}
}

func TestCLIStatusLanesAndPickSoftLane(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	deps := newTestCLIDeps(t, now, sampleAgyUsage, nil)

	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"status", "--json"}, strings.NewReader(""), &stdout, &stderr, deps); code != exitOK {
		t.Fatalf("status exit=%d stderr=%s", code, stderr.String())
	}
	var st statusOutput
	if err := json.Unmarshal(stdout.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	wantIDs := []string{"hard", "everyday", "quick"}
	if len(st.Lanes) != len(wantIDs) {
		t.Fatalf("lanes = %+v", st.Lanes)
	}
	for i, id := range wantIDs {
		if st.Lanes[i].ID != id || st.Lanes[i].Name == "" {
			t.Fatalf("lane %d = %+v, want id %s", i, st.Lanes[i], id)
		}
	}
	stdout.Reset()
	stderr.Reset()
	if code := runCLI([]string{"status"}, strings.NewReader(""), &stdout, &stderr, deps); code != exitOK {
		t.Fatalf("status text exit=%d", code)
	}
	if !strings.Contains(stdout.String(), "Lanes: hard (") {
		t.Fatalf("text status missing lanes: %s", stdout.String())
	}

	// Soft keyword match succeeds with a warning.
	stdout.Reset()
	stderr.Reset()
	code := runCLI([]string{"pick", "--lane", "light", "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("pick --lane light exit=%d stderr=%s", code, stderr.String())
	}
	var res engine.PickResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Lane != "quick" || res.Classifier != "explicit" || res.ClassifierFallbackReason != "" {
		t.Fatalf("unexpected: %+v", res)
	}
	if len(res.Warnings) == 0 || !strings.Contains(strings.Join(res.Warnings, "|"), `matched lane "quick" by keyword`) {
		t.Fatalf("missing warning: %v", res.Warnings)
	}

	// No match still exits 2.
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"pick", "--lane", "nonexistent", "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitUsage {
		t.Fatalf("expected exitUsage, got %d", code)
	}
	if !strings.Contains(stdout.String()+stderr.String(), "available: hard, everyday, quick") {
		t.Fatalf("error should list lanes: %s %s", stdout.String(), stderr.String())
	}
}
