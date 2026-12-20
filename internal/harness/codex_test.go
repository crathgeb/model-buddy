package harness

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
)

func TestCodexAdapterAppServerQuotaRolloverAndReservationPersistence(t *testing.T) {
	paths := testPaths(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	inflight := store.NewInflightStore(paths)
	inflight.Now = func() time.Time { return now.Add(-15 * time.Minute) }
	seededRes, err := inflight.Add(CodexHarnessID, CodexPoolID, 30*time.Minute)
	if err != nil {
		t.Fatalf("seed reservation: %v", err)
	}
	inflight.Now = func() time.Time { return now }

	future5h := now.Add(3 * time.Hour).Unix()
	future7d := now.Add(84 * time.Hour).Unix()

	var calledMethod string
	adapter := NewCodexAdapter(paths, inflight)
	adapter.SessionsDir = filepath.Join(t.TempDir(), "empty-sessions")
	adapter.Now = func() time.Time { return now }
	adapter.RPCCall = func(_ context.Context, method string, params any) (json.RawMessage, error) {
		calledMethod = method
		if params != nil {
			t.Errorf("expected nil params for %s, got %#v", method, params)
		}
		return json.RawMessage(`{
			"rateLimits": {
				"limitId": "codex",
				"planType": "pro",
				"primary":   {"usedPercent": 24.5, "windowDurationMins": 300,   "resetsAt": ` + jsonNumber(future5h) + `},
				"secondary": {"usedPercent": 61.0, "windowDurationMins": 10080, "resetsAt": ` + jsonNumber(future7d) + `}
			}
		}`), nil
	}

	if adapter.ID() != CodexHarnessID || adapter.DisplayName() != "Codex CLI" || adapter.Binary() != "codex" {
		t.Fatalf("unexpected codex adapter metadata: id=%q name=%q bin=%q", adapter.ID(), adapter.DisplayName(), adapter.Binary())
	}
	if !strings.Contains(adapter.SourceLabel(), "codex app-server") || !strings.Contains(adapter.DiscoveryCmd(), "codex app-server") {
		t.Fatalf("unexpected SourceLabel=%q DiscoveryCmd=%q", adapter.SourceLabel(), adapter.DiscoveryCmd())
	}

	snaps, err := adapter.FetchQuota(context.Background())
	if err != nil {
		t.Fatalf("FetchQuota: %v", err)
	}
	if calledMethod != "account/rateLimits/read" {
		t.Fatalf("calledMethod = %q, want account/rateLimits/read", calledMethod)
	}
	if len(snaps) != 1 {
		t.Fatalf("expected 1 snapshot, got %d", len(snaps))
	}
	s := snaps[0]
	if s.HarnessID != CodexHarnessID || s.PoolID != CodexPoolID || s.Source != CodexSourceAppServer || s.Stale {
		t.Fatalf("unexpected snapshot metadata: %+v", s)
	}
	if s.Burst5hPct != 24.5 || s.WeeklyUsedPct != 61.0 {
		t.Fatalf("expected burst=24.5 weekly=61.0, got burst=%.1f weekly=%.1f", s.Burst5hPct, s.WeeklyUsedPct)
	}
	if s.Burst5hResetAt == nil || s.Burst5hResetAt.Unix() != future5h {
		t.Fatalf("unexpected Burst5hResetAt: %v", s.Burst5hResetAt)
	}
	if s.WeeklyResetAt == nil || s.WeeklyResetAt.Unix() != future7d {
		t.Fatalf("unexpected WeeklyResetAt: %v", s.WeeklyResetAt)
	}

	// Verify usage/codex.json was atomically written.
	cache, err := LoadUsageCache(paths, CodexHarnessID)
	if err != nil || cache == nil || len(cache.Pools) != 1 || cache.Pools[0].Source != CodexSourceAppServer {
		t.Fatalf("unexpected usage cache: cache=%+v err=%v", cache, err)
	}

	// Verify active in-flight reservation is preserved after live FetchQuota.
	active, err := inflight.Active()
	if err != nil {
		t.Fatalf("Active: %v", err)
	}
	if len(active) != 1 || active[0].ID != seededRes.ID {
		t.Fatalf("expected reservation %q to persist across FetchQuota, got %+v", seededRes.ID, active)
	}

	// Verify rateLimitsByLimitId["codex"] fallback and expired reset rollover.
	past5h := now.Add(-10 * time.Minute).Unix()
	adapter.RPCCall = func(_ context.Context, method string, _ any) (json.RawMessage, error) {
		return json.RawMessage(`{
			"rateLimits": null,
			"rateLimitsByLimitId": {
				"codex": {
					"primary":   {"usedPercent": 92.0, "windowDurationMins": 300,   "resetsAt": ` + jsonNumber(past5h) + `},
					"secondary": {"usedPercent": 42.0, "windowDurationMins": 10080, "resetsAt": ` + jsonNumber(future7d) + `}
				}
			}
		}`), nil
	}
	snaps, err = adapter.FetchQuota(context.Background())
	if err != nil {
		t.Fatalf("FetchQuota (rateLimitsByLimitId): %v", err)
	}
	if snaps[0].Burst5hPct != 0 || snaps[0].Burst5hResetAt != nil {
		t.Errorf("expected expired 5h window rolled over to 0/nil, got %.1f / %v", snaps[0].Burst5hPct, snaps[0].Burst5hResetAt)
	}
	if snaps[0].WeeklyUsedPct != 42.0 {
		t.Errorf("expected weekly 42.0, got %.1f", snaps[0].WeeklyUsedPct)
	}
}

func TestCodexAdapterDiscoverModelsPaginationHiddenOrderAndDegradation(t *testing.T) {
	paths := testPaths(t)
	sessionsDir := filepath.Join(t.TempDir(), "sessions")
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	adapter := NewCodexAdapter(paths, nil)
	adapter.SessionsDir = sessionsDir
	adapter.ExtraModels = []string{"gpt-6.3-astra", "codex-custom-model"}
	adapter.Now = func() time.Time { return now }

	var seenCursors []string
	adapter.RPCCall = func(_ context.Context, method string, params any) (json.RawMessage, error) {
		if method != "model/list" {
			t.Fatalf("unexpected method %q", method)
		}
		cursor := ""
		if m, ok := params.(map[string]any); ok {
			if c, ok := m["cursor"].(string); ok {
				cursor = c
			}
		}
		seenCursors = append(seenCursors, cursor)

		if cursor == "" {
			return json.RawMessage(`{
				"data": [
					{
						"id": "gpt-6.3-astra",
						"model": "gpt-6.3-astra",
						"displayName": "GPT-6.3 Astra",
						"hidden": false,
						"isDefault": true,
						"supportedReasoningEfforts": [
							{"reasoningEffort": "low", "description": "Fast"},
							{"reasoningEffort": "medium", "description": "Balanced"},
							{"reasoningEffort": "high", "description": "Deep"},
							{"reasoningEffort": "max", "description": "Max"},
							{"reasoningEffort": "ultra", "description": "Ultra"},
							{"reasoningEffort": "persistent", "description": "Persistent"}
						]
					},
					{
						"id": "internal-hidden-model",
						"model": "internal-hidden-model",
						"displayName": "Hidden",
						"hidden": true,
						"supportedReasoningEfforts": [{"reasoningEffort": "low"}]
					}
				],
				"nextCursor": "page-2"
			}`), nil
		}
		if cursor == "page-2" {
			return json.RawMessage(`{
				"data": [
					{
						"id": "gpt-6-luna",
						"model": "gpt-6-luna",
						"displayName": "GPT-6 Luna",
						"hidden": false,
						"supportedReasoningEfforts": [
							{"reasoningEffort": "low"},
							{"reasoningEffort": "high"}
						]
					}
				],
				"nextCursor": ""
			}`), nil
		}
		return nil, errors.New("unexpected cursor")
	}

	models, pools, err := adapter.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels live: %v", err)
	}
	if !reflect.DeepEqual(seenCursors, []string{"", "page-2"}) {
		t.Fatalf("seenCursors = %v, want [\"\" \"page-2\"]", seenCursors)
	}
	if len(pools) != 1 || pools[0].ID != CodexPoolID {
		t.Fatalf("unexpected pools: %+v", pools)
	}

	// Expect gpt-6.3-astra, gpt-6-luna, and deduplicated extra codex-custom-model; hidden skipped.
	wantIDs := []string{"gpt-6.3-astra", "gpt-6-luna", "codex-custom-model"}
	var gotIDs []string
	for _, m := range models {
		gotIDs = append(gotIDs, m.ID)
		if m.PoolID != CodexPoolID {
			t.Errorf("model %q has PoolID=%q, want %q", m.ID, m.PoolID, CodexPoolID)
		}
	}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("discovered model IDs = %v, want %v", gotIDs, wantIDs)
	}
	// Advertised effort order must be preserved verbatim.
	wantEfforts := []string{"low", "medium", "high", "max", "ultra", "persistent"}
	if !reflect.DeepEqual(models[0].Efforts, wantEfforts) {
		t.Fatalf("models[0].Efforts = %v, want %v", models[0].Efforts, wantEfforts)
	}

	// Verify catalog was persisted to models/codex.json.
	cached, err := LoadModelCatalog(paths, CodexHarnessID)
	if err != nil || cached == nil || len(cached.Models) != 3 {
		t.Fatalf("unexpected persisted catalog: cached=%+v err=%v", cached, err)
	}

	// FormatCLIArgs checks.
	if got := adapter.FormatCLIArgs("gpt-6.3-astra", "ultra", models); !reflect.DeepEqual(got, []string{"--model", "gpt-6.3-astra", "-c", "model_reasoning_effort=ultra"}) {
		t.Errorf("FormatCLIArgs with effort = %v", got)
	}
	if got := adapter.FormatCLIArgs("gpt-6-luna", "", models); !reflect.DeepEqual(got, []string{"--model", "gpt-6-luna"}) {
		t.Errorf("FormatCLIArgs without effort = %v", got)
	}

	// Degradation (1): when live RPC fails and models/codex.json exists, return cached catalog + new extra_models.
	adapter.ExtraModels = []string{"codex-custom-model", "codex-offline-extra"}
	adapter.RPCCall = func(_ context.Context, _ string, _ any) (json.RawMessage, error) {
		return nil, errors.New("codex binary missing")
	}
	degradedModels, degradedPools, err := adapter.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels cached degradation: %v", err)
	}
	if len(degradedPools) != 1 || degradedPools[0].ID != CodexPoolID {
		t.Fatalf("unexpected degraded pools: %+v", degradedPools)
	}
	var degradedIDs []string
	for _, m := range degradedModels {
		degradedIDs = append(degradedIDs, m.ID)
	}
	if !reflect.DeepEqual(degradedIDs, []string{"gpt-6.3-astra", "gpt-6-luna", "codex-custom-model", "codex-offline-extra"}) {
		t.Fatalf("cached degradation IDs = %v", degradedIDs)
	}

	// Degradation (2): when live RPC fails and no cached models/codex.json exists,
	// return baseline + observed ~/.codex/sessions models + extra_models.
	freshPaths := testPaths(t)
	if err := os.MkdirAll(sessionsDir, 0700); err != nil {
		t.Fatalf("mkdir sessions: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionsDir, "rollout-1.jsonl"), []byte(
		`{"timestamp":"2026-12-19T10:00:00Z","type":"turn_context","payload":{"model":"gpt-5.4-codex"}}`+"\n",
	), 0600); err != nil {
		t.Fatalf("write session file: %v", err)
	}
	offlineAdapter := NewCodexAdapter(freshPaths, nil)
	offlineAdapter.SessionsDir = sessionsDir
	offlineAdapter.ExtraModels = []string{"codex-extra-only"}
	offlineAdapter.RPCCall = func(_ context.Context, _ string, _ any) (json.RawMessage, error) {
		return nil, errors.New("offline")
	}
	offlineModels, _, err := offlineAdapter.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels baseline degradation: %v", err)
	}
	has := map[string]bool{}
	for _, m := range offlineModels {
		has[m.ID] = true
	}
	for _, want := range []string{"gpt-5.3-codex", "o3", "gpt-5.4-codex", "codex-extra-only"} {
		if !has[want] {
			t.Errorf("baseline degradation missing %q", want)
		}
	}
}

func TestCodexAdapterSWRCachingAndCachedRollover(t *testing.T) {
	paths := testPaths(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	var rpcCalls atomic.Int32
	var spawnCalls atomic.Int32

	adapter := NewCodexAdapter(paths, nil)
	adapter.SessionsDir = filepath.Join(t.TempDir(), "empty")
	adapter.Now = func() time.Time { return now }
	adapter.SpawnRefresh = func(hID string) error {
		if hID != CodexHarnessID {
			t.Errorf("SpawnRefresh harnessID = %q, want %q", hID, CodexHarnessID)
		}
		spawnCalls.Add(1)
		return nil
	}
	adapter.RPCCall = func(_ context.Context, _ string, _ any) (json.RawMessage, error) {
		rpcCalls.Add(1)
		reset5h := now.Add(4 * time.Hour).Unix()
		reset7d := now.Add(120 * time.Hour).Unix()
		return json.RawMessage(`{
			"rateLimits": {
				"primary":   {"usedPercent": 15.0, "windowDurationMins": 300,   "resetsAt": ` + jsonNumber(reset5h) + `},
				"secondary": {"usedPercent": 22.0, "windowDurationMins": 10080, "resetsAt": ` + jsonNumber(reset7d) + `}
			}
		}`), nil
	}

	// 1. Fresh cache (age = 30s <= 60s) with an expired 5h window:
	//    served without RPC or spawn, and expired 5h window is rolled over to 0/nil!
	expired5h := now.Add(-10 * time.Second)
	future7d := now.Add(72 * time.Hour)
	_ = SaveUsageCache(paths, UsageCache{
		HarnessID: CodexHarnessID,
		FetchedAt: now.Add(-30 * time.Second),
		Pools: []PoolSnapshot{{
			HarnessID:      CodexHarnessID,
			PoolID:         CodexPoolID,
			PoolLabel:      CodexPoolLabel,
			WeeklyUsedPct:  55.0,
			WeeklyResetAt:  &future7d,
			Burst5hPct:     91.0,
			Burst5hResetAt: &expired5h,
			FetchedAt:      now.Add(-30 * time.Second),
			Source:         CodexSourceAppServer,
		}},
	})

	res, err := adapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("FetchQuotaWithMode fresh: %v", err)
	}
	if !res.FromCache || res.SpawnedSWR || rpcCalls.Load() != 0 || spawnCalls.Load() != 0 {
		t.Fatalf("fresh cache should not call RPC or spawn: res=%+v rpc=%d spawn=%d", res, rpcCalls.Load(), spawnCalls.Load())
	}
	if res.Snapshots[0].Burst5hPct != 0 || res.Snapshots[0].Burst5hResetAt != nil {
		t.Fatalf("expected expired cached 5h window rolled over to 0/nil, got %.1f / %v", res.Snapshots[0].Burst5hPct, res.Snapshots[0].Burst5hResetAt)
	}
	if res.Snapshots[0].WeeklyUsedPct != 55.0 {
		t.Fatalf("expected cached weekly 55.0, got %.1f", res.Snapshots[0].WeeklyUsedPct)
	}

	// 2. SWR window (age = 5m, 60s < age <= 30m): served immediately from cache + spawns _refresh.
	_ = SaveUsageCache(paths, UsageCache{
		HarnessID: CodexHarnessID,
		FetchedAt: now.Add(-5 * time.Minute),
		Pools: []PoolSnapshot{{
			HarnessID:     CodexHarnessID,
			PoolID:        CodexPoolID,
			PoolLabel:     CodexPoolLabel,
			WeeklyUsedPct: 48.0,
			WeeklyResetAt: &future7d,
			Burst5hPct:    20.0,
			FetchedAt:     now.Add(-5 * time.Minute),
			Source:        CodexSourceAppServer,
		}},
	})
	res, err = adapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("FetchQuotaWithMode SWR: %v", err)
	}
	if !res.FromCache || !res.SpawnedSWR || rpcCalls.Load() != 0 || spawnCalls.Load() != 1 {
		t.Fatalf("SWR should serve cache and spawn once without RPC: res=%+v rpc=%d spawn=%d", res, rpcCalls.Load(), spawnCalls.Load())
	}

	// 3. QuotaModeFresh bypasses fresh/SWR cache and runs live RPC.
	res, err = adapter.FetchQuotaWithMode(context.Background(), QuotaModeFresh)
	if err != nil {
		t.Fatalf("FetchQuotaWithMode QuotaModeFresh: %v", err)
	}
	if res.FromCache || rpcCalls.Load() != 1 || res.Snapshots[0].WeeklyUsedPct != 22.0 {
		t.Fatalf("QuotaModeFresh expected live fetch: res=%+v rpc=%d", res, rpcCalls.Load())
	}

	// 4. Expired cache (age = 45m > 30m) in QuotaModeSWR performs synchronous live fetch.
	_ = SaveUsageCache(paths, UsageCache{
		HarnessID: CodexHarnessID,
		FetchedAt: now.Add(-45 * time.Minute),
		Pools: []PoolSnapshot{{
			HarnessID:     CodexHarnessID,
			PoolID:        CodexPoolID,
			PoolLabel:     CodexPoolLabel,
			WeeklyUsedPct: 70.0,
			FetchedAt:     now.Add(-45 * time.Minute),
			Source:        CodexSourceAppServer,
		}},
	})
	res, err = adapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("FetchQuotaWithMode expired: %v", err)
	}
	if res.FromCache || rpcCalls.Load() != 2 || res.Snapshots[0].WeeklyUsedPct != 22.0 {
		t.Fatalf("expired cache should trigger synchronous live fetch: res=%+v rpc=%d", res, rpcCalls.Load())
	}
}

func TestCodexAdapterFallbackChainJSONLStaleCacheAndFailOpen(t *testing.T) {
	paths := testPaths(t)
	sessionsDir := filepath.Join(t.TempDir(), "sessions")
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	adapter := NewCodexAdapter(paths, nil)
	adapter.SessionsDir = sessionsDir
	adapter.Now = func() time.Time { return now }
	adapter.RPCCall = func(_ context.Context, _ string, _ any) (json.RawMessage, error) {
		return nil, errors.New("app-server unavailable")
	}

	// Fallback (1): ~/.codex/sessions JSONL rate_limits with newest entry & expired 5h rollover.
	dayDir := filepath.Join(sessionsDir, "2026", "12", "19")
	if err := os.MkdirAll(dayDir, 0700); err != nil {
		t.Fatalf("mkdir dayDir: %v", err)
	}
	expired5h := now.Add(-30 * time.Minute).Unix()
	future7d := now.Add(84 * time.Hour).Unix()
	sessionFile := filepath.Join(dayDir, "rollout-1.jsonl")
	fixture := strings.Join([]string{
		`not-json-ignored`,
		`{"timestamp":"2026-12-19T11:30:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":75.0,"window_minutes":300,"resets_at":` + jsonNumber(expired5h) + `},"secondary":{"used_percent":64.2,"window_minutes":10080,"resets_at":` + jsonNumber(future7d) + `}}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(sessionFile, []byte(fixture), 0600); err != nil {
		t.Fatalf("write session fixture: %v", err)
	}

	res, err := adapter.FetchQuotaWithMode(context.Background(), QuotaModeFresh)
	if err != nil {
		t.Fatalf("Fallback (1) JSONL: %v", err)
	}
	if len(res.Snapshots) != 1 || res.Snapshots[0].Source != CodexSourceJSONL || res.Snapshots[0].Stale {
		t.Fatalf("expected fresh codex-jsonl fallback snapshot, got %+v", res.Snapshots)
	}
	if res.Snapshots[0].Burst5hPct != 0 || res.Snapshots[0].Burst5hResetAt != nil {
		t.Errorf("expected expired 5h window rolled over in JSONL fallback, got %.1f / %v", res.Snapshots[0].Burst5hPct, res.Snapshots[0].Burst5hResetAt)
	}
	if res.Snapshots[0].WeeklyUsedPct != 64.2 {
		t.Errorf("expected weekly 64.2 from JSONL fallback, got %.1f", res.Snapshots[0].WeeklyUsedPct)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "falling back to ~/.codex/sessions JSONL") {
		t.Errorf("expected JSONL fallback warning, got %v", res.Warnings)
	}

	// JSONL fallback marks Stale=true when >6h old.
	adapter.Now = func() time.Time { return now.Add(7 * time.Hour) }
	res, err = adapter.FetchQuotaWithMode(context.Background(), QuotaModeFresh)
	if err != nil {
		t.Fatalf("Fallback (1) stale JSONL: %v", err)
	}
	if !res.Snapshots[0].Stale {
		t.Errorf("expected Stale=true for >6h JSONL entry")
	}

	// Fallback (2): remove sessions dir, seed expired usage/codex.json cache -> returns stale cache with rollover.
	adapter.Now = func() time.Time { return now }
	adapter.SessionsDir = filepath.Join(t.TempDir(), "missing-sessions")
	expiredReset := now.Add(-1 * time.Hour)
	validReset := now.Add(48 * time.Hour)
	_ = SaveUsageCache(paths, UsageCache{
		HarnessID: CodexHarnessID,
		FetchedAt: now.Add(-2 * time.Hour),
		Pools: []PoolSnapshot{{
			HarnessID:      CodexHarnessID,
			PoolID:         CodexPoolID,
			PoolLabel:      CodexPoolLabel,
			WeeklyUsedPct:  52.0,
			WeeklyResetAt:  &validReset,
			Burst5hPct:     88.0,
			Burst5hResetAt: &expiredReset,
			FetchedAt:      now.Add(-2 * time.Hour),
			Source:         CodexSourceAppServer,
		}},
	})

	res, err = adapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("Fallback (2) stale cache: %v", err)
	}
	if len(res.Snapshots) != 1 || !res.Snapshots[0].Stale || res.Snapshots[0].Source != CodexSourceAppServer {
		t.Fatalf("expected stale cached snapshot, got %+v", res.Snapshots)
	}
	if res.Snapshots[0].Burst5hPct != 0 || res.Snapshots[0].WeeklyUsedPct != 52.0 {
		t.Errorf("expected rolled-over stale cache (burst=0 weekly=52), got burst=%.1f weekly=%.1f", res.Snapshots[0].Burst5hPct, res.Snapshots[0].WeeklyUsedPct)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "stale cached snapshot") {
		t.Errorf("expected stale cache warning, got %v", res.Warnings)
	}

	// Fallback (3): no sessions and no cache -> fail open (Source="none", Stale=true) with actionable warning.
	emptyPaths := testPaths(t)
	failOpenAdapter := NewCodexAdapter(emptyPaths, nil)
	failOpenAdapter.SessionsDir = filepath.Join(t.TempDir(), "does-not-exist")
	failOpenAdapter.Now = func() time.Time { return now }
	failOpenAdapter.RPCCall = func(_ context.Context, _ string, _ any) (json.RawMessage, error) {
		return nil, errors.New("exec: codex: not found")
	}

	res, err = failOpenAdapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
	if err != nil {
		t.Fatalf("Fallback (3) fail-open: %v", err)
	}
	if len(res.Snapshots) != 1 || res.Snapshots[0].Source != "none" || !res.Snapshots[0].Stale {
		t.Fatalf("expected fail-open snapshot (Source=none, Stale=true), got %+v", res.Snapshots)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "model-buddy setup codex") {
		t.Errorf("expected actionable setup codex warning, got %v", res.Warnings)
	}
}

func TestCodexAdapterRealStdioSubprocessHandshakeAndTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake binary requires POSIX /bin/sh")
	}

	paths := testPaths(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	future5h := now.Add(4 * time.Hour).Unix()
	future7d := now.Add(100 * time.Hour).Unix()

	fakeBin := filepath.Join(t.TempDir(), "fake-codex")
	script := `#!/bin/sh
if [ "$1" != "app-server" ] || [ "$2" != "--stdio" ]; then
  echo "unexpected args: $*" >&2
  exit 2
fi
echo "WARNING: non-json stray startup line"
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*)
      echo '{"jsonrpc":"2.0","id":1,"result":{"serverInfo":{"name":"codex-fake"}}}'
      ;;
    *'"method":"initialized"'*)
      echo '{"jsonrpc":"2.0","method":"server/ready","params":{}}'
      ;;
    *'"method":"account/rateLimits/read"'*)
      echo '{"jsonrpc":"2.0","id":2,"result":{"rateLimits":{"primary":{"usedPercent":12,"windowDurationMins":300,"resetsAt":` + jsonNumber(future5h) + `},"secondary":{"usedPercent":34,"windowDurationMins":10080,"resetsAt":` + jsonNumber(future7d) + `}}}}'
      ;;
    *'"method":"model/list"'*)
      echo '{"jsonrpc":"2.0","id":2,"result":{"data":[{"id":"gpt-6.3-astra","model":"gpt-6.3-astra","displayName":"GPT-6.3 Astra","hidden":false,"supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"high"}]}],"nextCursor":""}}'
      ;;
  esac
done
exit 0
`
	if err := os.WriteFile(fakeBin, []byte(script), 0700); err != nil {
		t.Fatalf("write fake codex script: %v", err)
	}

	adapter := NewCodexAdapter(paths, nil)
	adapter.BinaryPath = fakeBin
	adapter.Now = func() time.Time { return now }

	snaps, err := adapter.FetchQuota(context.Background())
	if err != nil {
		t.Fatalf("FetchQuota via real stdio subprocess: %v", err)
	}
	if len(snaps) != 1 || snaps[0].Source != CodexSourceAppServer || snaps[0].Burst5hPct != 12 || snaps[0].WeeklyUsedPct != 34 {
		t.Fatalf("unexpected stdio FetchQuota snaps: %+v", snaps)
	}

	models, _, err := adapter.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels via real stdio subprocess: %v", err)
	}
	if len(models) != 1 || models[0].ID != "gpt-6.3-astra" || !reflect.DeepEqual(models[0].Efforts, []string{"low", "high"}) {
		t.Fatalf("unexpected stdio DiscoverModels result: %+v", models)
	}

	// Verify timeout terminates hung subprocess cleanly without leaking.
	hangBin := filepath.Join(t.TempDir(), "hang-codex")
	hangScript := "#!/bin/sh\nsleep 30\n"
	if err := os.WriteFile(hangBin, []byte(hangScript), 0700); err != nil {
		t.Fatalf("write hang script: %v", err)
	}
	adapter.BinaryPath = hangBin
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = adapter.FetchQuota(ctx)
	if err == nil {
		t.Fatalf("expected timeout error from hung codex app-server")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout took too long (%v); subprocess may not have been terminated promptly", elapsed)
	}
}
