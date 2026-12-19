package harness

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
)

func TestCodexAdapterValidRateLimitsNewestSessionAndDiscovery(t *testing.T) {
	paths := testPaths(t)
	sessionsDir := filepath.Join(t.TempDir(), "sessions")

	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	inflight := store.NewInflightStore(paths)
	inflight.Now = func() time.Time { return now.Add(-15 * time.Minute) }

	// Seed an active reservation before the newer session rate_limits timestamp;
	// reading newer telemetry must NOT delete active reservations.
	seededRes, err := inflight.Add(CodexHarnessID, CodexPoolID, 30*time.Minute)
	if err != nil {
		t.Fatalf("seed reservation: %v", err)
	}
	inflight.Now = func() time.Time { return now }

	// Older session file (2026/12/17).
	olderDir := filepath.Join(sessionsDir, "2026", "12", "17")
	if err := os.MkdirAll(olderDir, 0700); err != nil {
		t.Fatalf("mkdir older: %v", err)
	}
	olderPath := filepath.Join(olderDir, "rollout-2026-12-17T10-00-00-abc.jsonl")
	olderFixture := strings.Join([]string{
		`{"timestamp":"2026-12-17T10:00:00Z","type":"session_meta","payload":{"id":"s1","model":"gpt-5.3-codex-preview"}}`,
		`{"timestamp":"2026-12-17T10:05:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":12.0,"window_minutes":300,"resets_at":1797520000},"secondary":{"used_percent":20.0,"window_minutes":10080,"resets_at":1798000000}}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(olderPath, []byte(olderFixture), 0600); err != nil {
		t.Fatalf("write older fixture: %v", err)
	}
	oldMod := now.Add(-24 * time.Hour)
	_ = os.Chtimes(olderPath, oldMod, oldMod)

	// Newer session file (2026/12/18) with two rate_limits entries; the second entry is latest.
	newerDir := filepath.Join(sessionsDir, "2026", "12", "18")
	if err := os.MkdirAll(newerDir, 0700); err != nil {
		t.Fatalf("mkdir newer: %v", err)
	}
	future5h := now.Add(3 * time.Hour).Unix()
	future7d := now.Add(84 * time.Hour).Unix()
	newerPath := filepath.Join(newerDir, "rollout-2026-12-18T19-45-00-def.jsonl")
	newerFixture := strings.Join([]string{
		`{"timestamp":"2026-12-18T19:45:00Z","type":"turn_context","payload":{"model":"gpt-5.4-codex"}}`,
		`not-json-line-ignored`,
		`{"timestamp":"2026-12-18T19:50:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":25.0,"window_minutes":300,"resets_at":` + jsonNumber(future5h) + `},"secondary":{"used_percent":55.0,"window_minutes":10080,"resets_at":` + jsonNumber(future7d) + `}}}}`,
		`{"timestamp":"2026-12-18T19:55:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":38.5,"window_minutes":300,"resets_at":` + jsonNumber(future5h) + `},"secondary":{"used_percent":64.2,"window_minutes":10080,"resets_at":` + jsonNumber(future7d) + `}}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(newerPath, []byte(newerFixture), 0600); err != nil {
		t.Fatalf("write newer fixture: %v", err)
	}
	newMod := now.Add(-5 * time.Minute)
	_ = os.Chtimes(newerPath, newMod, newMod)

	adapter := NewCodexAdapter(paths, inflight)
	adapter.SessionsDir = sessionsDir
	adapter.ExtraModels = []string{"codex-custom-model"}
	adapter.Now = func() time.Time { return now }

	if adapter.ID() != "codex" || adapter.DisplayName() != "Codex CLI" || adapter.Binary() != "codex" {
		t.Fatalf("unexpected codex adapter metadata: id=%q name=%q bin=%q", adapter.ID(), adapter.DisplayName(), adapter.Binary())
	}

	// FetchQuota selects the newest entry from the newest session file.
	snaps, err := adapter.FetchQuota(context.Background())
	if err != nil {
		t.Fatalf("FetchQuota: %v", err)
	}
	if len(snaps) != 1 {
		t.Fatalf("expected 1 snapshot, got %d", len(snaps))
	}
	s := snaps[0]
	if s.HarnessID != CodexHarnessID || s.PoolID != CodexPoolID || s.Source != CodexSourceJSONL || s.Stale {
		t.Fatalf("unexpected snapshot metadata: %+v", s)
	}
	if s.Burst5hPct != 38.5 || s.WeeklyUsedPct != 64.2 {
		t.Fatalf("expected burst=38.5 weekly=64.2, got burst=%.1f weekly=%.1f", s.Burst5hPct, s.WeeklyUsedPct)
	}
	if s.Burst5hResetAt == nil || s.Burst5hResetAt.Unix() != future5h {
		t.Fatalf("unexpected Burst5hResetAt: %v", s.Burst5hResetAt)
	}
	if s.WeeklyResetAt == nil || s.WeeklyResetAt.Unix() != future7d {
		t.Fatalf("unexpected WeeklyResetAt: %v", s.WeeklyResetAt)
	}

	// Verify active in-flight reservation is preserved after reading newer session rate_limits.
	active, err := inflight.Active()
	if err != nil {
		t.Fatalf("Active: %v", err)
	}
	if len(active) != 1 || active[0].ID != seededRes.ID {
		t.Fatalf("expected codex reservation %q to persist across FetchQuota, got %+v", seededRes.ID, active)
	}

	// DiscoverModels includes baseline, observed session models, and extra_models.
	models, pools, err := adapter.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels: %v", err)
	}
	if len(pools) != 1 || pools[0].ID != CodexPoolID {
		t.Fatalf("unexpected pools: %+v", pools)
	}
	has := map[string]bool{}
	for _, m := range models {
		has[m.ID] = true
	}
	for _, want := range []string{"gpt-5.3-codex", "gpt-5.2-codex", "o3", "gpt-5.3-codex-preview", "gpt-5.4-codex", "codex-custom-model"} {
		if !has[want] {
			t.Errorf("DiscoverModels missing %q", want)
		}
	}

	// FormatCLIArgs checks.
	if got := adapter.FormatCLIArgs("gpt-5.3-codex", "high", models); !reflect.DeepEqual(got, []string{"--model", "gpt-5.3-codex", "-c", "model_reasoning_effort=high"}) {
		t.Errorf("FormatCLIArgs with effort = %v", got)
	}
	if got := adapter.FormatCLIArgs("o4-mini", "", models); !reflect.DeepEqual(got, []string{"--model", "o4-mini"}) {
		t.Errorf("FormatCLIArgs without effort = %v", got)
	}
}

func TestCodexAdapterExpiredRolloverAndStaleness(t *testing.T) {
	paths := testPaths(t)
	sessionsDir := filepath.Join(t.TempDir(), "sessions")
	if err := os.MkdirAll(sessionsDir, 0700); err != nil {
		t.Fatalf("mkdir sessions: %v", err)
	}

	entryTime := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	reset5h := entryTime.Add(2 * time.Hour).Unix()  // 14:00Z
	reset7d := entryTime.Add(48 * time.Hour).Unix() // Dec 20 12:00Z

	fixture := `{"timestamp":"2026-12-18T12:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":88.0,"window_minutes":300,"resets_at":` + jsonNumber(reset5h) + `},"secondary":{"used_percent":77.0,"window_minutes":10080,"resets_at":` + jsonNumber(reset7d) + `}}}}` + "\n"
	if err := os.WriteFile(filepath.Join(sessionsDir, "rollout-1.jsonl"), []byte(fixture), 0600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	// 3 hours later (15:00Z): 5h window rolled over -> 0/nil; weekly still 77%; not yet stale (<= 6h).
	now := entryTime.Add(3 * time.Hour)
	adapter := NewCodexAdapter(paths, nil)
	adapter.SessionsDir = sessionsDir
	adapter.Now = func() time.Time { return now }

	snaps, err := adapter.FetchQuota(context.Background())
	if err != nil {
		t.Fatalf("FetchQuota at +3h: %v", err)
	}
	if snaps[0].Burst5hPct != 0 || snaps[0].Burst5hResetAt != nil {
		t.Errorf("expected expired 5h window rolled over to 0/nil, got %.1f / %v", snaps[0].Burst5hPct, snaps[0].Burst5hResetAt)
	}
	if snaps[0].WeeklyUsedPct != 77.0 || snaps[0].Stale {
		t.Errorf("expected weekly 77%% and Stale=false at +3h, got %+v", snaps[0])
	}

	// 7 hours later (19:00Z): > 6h stale -> Stale=true + warning via FetchQuotaWithMode.
	now = entryTime.Add(7 * time.Hour)
	qRes, err := adapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("FetchQuotaWithMode at +7h: %v", err)
	}
	if !qRes.Snapshots[0].Stale {
		t.Errorf("expected Stale=true after 7h")
	}
	if len(qRes.Warnings) == 0 || !strings.Contains(qRes.Warnings[0], "stale") {
		t.Errorf("expected stale warning, got %v", qRes.Warnings)
	}

	// 49 hours later: weekly window also rolled over -> both 0/nil.
	now = entryTime.Add(49 * time.Hour)
	snaps, err = adapter.FetchQuota(context.Background())
	if err != nil {
		t.Fatalf("FetchQuota at +49h: %v", err)
	}
	if snaps[0].WeeklyUsedPct != 0 || snaps[0].WeeklyResetAt != nil {
		t.Errorf("expected expired weekly window rolled over to 0/nil, got %.1f / %v", snaps[0].WeeklyUsedPct, snaps[0].WeeklyResetAt)
	}
}

func TestCodexAdapterMissingDirFailOpen(t *testing.T) {
	paths := testPaths(t)
	adapter := NewCodexAdapter(paths, nil)
	adapter.SessionsDir = filepath.Join(t.TempDir(), "does-not-exist")

	qRes, err := adapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("FetchQuotaWithMode missing dir should fail open without error: %v", err)
	}
	if len(qRes.Snapshots) != 1 || qRes.Snapshots[0].Source != "none" || !qRes.Snapshots[0].Stale {
		t.Fatalf("expected fail-open snapshot with Source=none Stale=true, got %+v", qRes.Snapshots)
	}
	if len(qRes.Warnings) == 0 {
		t.Fatalf("expected non-fatal missing telemetry warning")
	}

	// DiscoverModels still returns baseline catalog when sessions dir is missing.
	models, pools, err := adapter.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels missing dir: %v", err)
	}
	if len(models) == 0 || len(pools) != 1 {
		t.Fatalf("expected baseline catalog even when sessions dir missing, got models=%d pools=%d", len(models), len(pools))
	}
}
