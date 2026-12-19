package harness

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/store"
)

func TestCustomShellAdapterValidCatalogUsageAndCLIArgs(t *testing.T) {
	paths := testPaths(t)
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	inflight := store.NewInflightStore(paths)
	inflight.Now = func() time.Time { return now.Add(-1 * time.Minute) }
	seededRes, err := inflight.Add("my-cli", "my-pool", 15*time.Minute)
	if err != nil {
		t.Fatalf("seed reservation: %v", err)
	}
	inflight.Now = func() time.Time { return now }

	cfg := config.HarnessConfig{
		Enabled:     true,
		Type:        "custom",
		DisplayName: "My Custom CLI",
		Binary:      "mycli",
		ExtraModels: []string{"manual-v1"},
		DiscoverCmd: `printf '%s\n' '{"models":[{"id":"pro-1","label":"Pro 1","pool_id":"my-pool","efforts":["low","high"],"raw_model_ids":{"high":"pro-1-high"}}],"pools":[{"id":"my-pool","label":"My Pool"}]}'`,
		UsageCmd:    `printf '%s\n' '{"pools":[{"pool_id":"my-pool","pool_label":"My Pool","weekly_used_pct":42.5,"weekly_reset_at":"2026-12-22T00:00:00Z","burst_5h_pct":15.0,"burst_5h_reset_at":"2026-12-19T00:00:00Z"}]}'`,
		TimeoutMS:   3000,
		ModelFlag:   "-m",
		EffortFlag:  "-e",
		DefaultPool: "my-pool",
	}

	adapter := NewCustomShellAdapter("my-cli", cfg, paths, inflight)
	adapter.Now = func() time.Time { return now }

	if adapter.ID() != "my-cli" || adapter.DisplayName() != "My Custom CLI" || adapter.Binary() != "mycli" {
		t.Fatalf("unexpected custom metadata: id=%q name=%q bin=%q", adapter.ID(), adapter.DisplayName(), adapter.Binary())
	}

	// DiscoverModels parses catalog + extra_models.
	models, pools, err := adapter.DiscoverModels(context.Background())
	if err != nil {
		t.Fatalf("DiscoverModels: %v", err)
	}
	if len(models) != 2 || models[0].ID != "pro-1" || models[1].ID != "manual-v1" {
		t.Fatalf("unexpected models: %+v", models)
	}
	if len(pools) != 1 || pools[0].ID != "my-pool" {
		t.Fatalf("unexpected pools: %+v", pools)
	}

	// FormatCLIArgs respects RawModelIDs and custom flags.
	if got := adapter.FormatCLIArgs("pro-1", "high", models); !reflect.DeepEqual(got, []string{"-m", "pro-1-high"}) {
		t.Errorf("FormatCLIArgs raw = %v, want [-m pro-1-high]", got)
	}
	if got := adapter.FormatCLIArgs("pro-1", "low", models); !reflect.DeepEqual(got, []string{"-m", "pro-1", "-e", "low"}) {
		t.Errorf("FormatCLIArgs effort = %v, want [-m pro-1 -e low]", got)
	}
	if got := adapter.FormatCLIArgs("manual-v1", "", models); !reflect.DeepEqual(got, []string{"-m", "manual-v1"}) {
		t.Errorf("FormatCLIArgs no-effort = %v, want [-m manual-v1]", got)
	}

	// FetchQuotaWithMode parses JSON usage, caches it, and preserves active reservations.
	qRes, err := adapter.FetchQuotaWithMode(context.Background(), QuotaModeFresh)
	if err != nil {
		t.Fatalf("FetchQuotaWithMode: %v", err)
	}
	if len(qRes.Snapshots) != 1 || qRes.FromCache {
		t.Fatalf("unexpected quota result: %+v", qRes)
	}
	s := qRes.Snapshots[0]
	if s.HarnessID != "my-cli" || s.PoolID != "my-pool" || s.WeeklyUsedPct != 42.5 || s.Burst5hPct != 15.0 || s.Source != CustomUsageSource || s.Stale {
		t.Fatalf("unexpected snapshot: %+v", s)
	}
	active, _ := inflight.Active()
	if len(active) != 1 || active[0].ID != seededRes.ID {
		t.Fatalf("expected custom harness reservation %q to persist across FetchQuotaWithMode, got %+v", seededRes.ID, active)
	}
}

func TestCustomShellAdapterNonZeroExitMalformedJSONAndTimeout(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)

	t.Run("non-zero exit fails open with warning", func(t *testing.T) {
		paths := testPaths(t)
		adapter := NewCustomShellAdapter("fail-cli", config.HarnessConfig{
			Enabled:     true,
			Type:        "custom",
			DiscoverCmd: "echo 'boom' >&2; exit 7",
			UsageCmd:    "echo 'quota error' >&2; exit 42",
			TimeoutMS:   2000,
		}, paths, nil)
		adapter.Now = func() time.Time { return now }

		if _, _, err := adapter.DiscoverModels(context.Background()); err == nil {
			t.Fatalf("expected error from failing discover_cmd")
		}

		qRes, err := adapter.FetchQuotaWithMode(context.Background(), QuotaModeSWR)
		if err != nil {
			t.Fatalf("FetchQuotaWithMode should fail open on non-zero exit: %v", err)
		}
		if len(qRes.Snapshots) != 1 || qRes.Snapshots[0].Source != "none" || !qRes.Snapshots[0].Stale {
			t.Fatalf("expected fail-open snapshot, got %+v", qRes.Snapshots)
		}
		if len(qRes.Warnings) == 0 || !strings.Contains(qRes.Warnings[0], "quota error") {
			t.Fatalf("expected warning with stderr details, got %v", qRes.Warnings)
		}
	})

	t.Run("malformed JSON fails open with warning and falls back to stale cache if present", func(t *testing.T) {
		paths := testPaths(t)
		adapter := NewCustomShellAdapter("badjson-cli", config.HarnessConfig{
			Enabled:     true,
			Type:        "custom",
			DiscoverCmd: `printf '{not valid json'`,
			UsageCmd:    `printf '{not valid json'`,
			TimeoutMS:   2000,
		}, paths, nil)
		adapter.Now = func() time.Time { return now }

		if _, _, err := adapter.DiscoverModels(context.Background()); err == nil {
			t.Fatalf("expected error from malformed discover_cmd JSON")
		}

		// No prior cache -> fail open with Source=none.
		qRes, err := adapter.FetchQuotaWithMode(context.Background(), QuotaModeFresh)
		if err != nil {
			t.Fatalf("FetchQuotaWithMode should fail open on malformed JSON: %v", err)
		}
		if qRes.Snapshots[0].Source != "none" || !qRes.Snapshots[0].Stale || len(qRes.Warnings) == 0 {
			t.Fatalf("expected fail-open with warning, got %+v", qRes)
		}

		// Seed prior cache -> falls back to stale cached snapshot on subsequent failure.
		_ = SaveUsageCache(paths, UsageCache{
			HarnessID: "badjson-cli",
			FetchedAt: now.Add(-5 * time.Minute),
			Pools: []PoolSnapshot{{
				HarnessID:     "badjson-cli",
				PoolID:        "badjson-cli-main",
				WeeklyUsedPct: 50,
				FetchedAt:     now.Add(-5 * time.Minute),
				Source:        CustomUsageSource,
			}},
		})
		qRes2, err := adapter.FetchQuotaWithMode(context.Background(), QuotaModeFresh)
		if err != nil {
			t.Fatalf("FetchQuotaWithMode stale fallback: %v", err)
		}
		if !qRes2.FromCache || !qRes2.Snapshots[0].Stale || qRes2.Snapshots[0].WeeklyUsedPct != 50 || len(qRes2.Warnings) == 0 {
			t.Fatalf("expected stale cache fallback with warning, got %+v", qRes2)
		}
	})

	t.Run("timeout handling fails open promptly", func(t *testing.T) {
		paths := testPaths(t)
		adapter := NewCustomShellAdapter("slow-cli", config.HarnessConfig{
			Enabled:     true,
			Type:        "custom",
			DiscoverCmd: "sleep 5",
			UsageCmd:    "sleep 5",
			TimeoutMS:   120,
		}, paths, nil)
		adapter.Now = func() time.Time { return now }

		start := time.Now()
		_, _, err := adapter.DiscoverModels(context.Background())
		elapsed := time.Since(start)
		if err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("expected timeout error from discover_cmd, got err=%v", err)
		}
		if elapsed > 2*time.Second {
			t.Fatalf("discover_cmd timeout took too long: %v", elapsed)
		}

		start = time.Now()
		qRes, qErr := adapter.FetchQuotaWithMode(context.Background(), QuotaModeFresh)
		elapsed = time.Since(start)
		if qErr != nil {
			t.Fatalf("FetchQuotaWithMode should fail open on timeout: %v", qErr)
		}
		if elapsed > 2*time.Second {
			t.Fatalf("usage_cmd timeout took too long: %v", elapsed)
		}
		if qRes.Snapshots[0].Source != "none" || !qRes.Snapshots[0].Stale || len(qRes.Warnings) == 0 || !strings.Contains(qRes.Warnings[0], "timed out") {
			t.Fatalf("expected timeout warning and fail-open snapshot, got %+v", qRes)
		}
	})
}

func TestRegistryForConfigRegistersCodexAndCustomHarnesses(t *testing.T) {
	paths := testPaths(t)
	cfg := config.Default()
	cfg.Harnesses["zeta-cli"] = config.HarnessConfig{
		Enabled:     true,
		Type:        "custom",
		DisplayName: "Zeta CLI",
		Binary:      "zeta",
	}
	cfg.Harnesses["alpha-cli"] = config.HarnessConfig{
		Enabled:     true,
		Type:        "custom",
		DisplayName: "Alpha CLI",
		Binary:      "alpha",
	}

	reg := RegistryForConfig(paths, nil, cfg)
	wantIDs := []string{ClaudeHarnessID, AgyHarnessID, CodexHarnessID, "alpha-cli", "zeta-cli"}
	if got := reg.IDs(); !reflect.DeepEqual(got, wantIDs) {
		t.Fatalf("RegistryForConfig IDs = %v, want %v", got, wantIDs)
	}
	alpha, ok := reg.Get("alpha-cli")
	if !ok || alpha.DisplayName() != "Alpha CLI" || alpha.Binary() != "alpha" {
		t.Fatalf("unexpected alpha-cli adapter: ok=%v adapter=%+v", ok, alpha)
	}
}
