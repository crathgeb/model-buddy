package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/classifier"
	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/store"
)

type stubAdapter struct {
	id       string
	name     string
	binary   string
	snaps    []harness.PoolSnapshot
	warnings []string
}

func (s *stubAdapter) ID() string          { return s.id }
func (s *stubAdapter) DisplayName() string { return s.name }
func (s *stubAdapter) Binary() string      { return s.binary }
func (s *stubAdapter) SourceLabel() string { return "stub" }
func (s *stubAdapter) DiscoveryCmd() string {
	return "stub"
}
func (s *stubAdapter) DiscoverModels(_ context.Context) ([]harness.ModelSpec, []harness.PoolMeta, error) {
	return nil, nil, nil
}
func (s *stubAdapter) FetchQuota(_ context.Context) ([]harness.PoolSnapshot, error) {
	return s.snaps, nil
}
func (s *stubAdapter) FetchQuotaWithMode(_ context.Context, _ harness.QuotaFetchMode) (harness.QuotaFetchResult, error) {
	return harness.QuotaFetchResult{Snapshots: s.snaps, Warnings: s.warnings}, nil
}
func (s *stubAdapter) FormatCLIArgs(model, effort string, catalog []harness.ModelSpec) []string {
	if s.id == harness.AgyHarnessID {
		return (&harness.AntigravityAdapter{}).FormatCLIArgs(model, effort, catalog)
	}
	return (&harness.ClaudeCodeAdapter{}).FormatCLIArgs(model, effort, catalog)
}

func newTestEnv(t *testing.T, now time.Time, ccSnap, agyGeminiSnap, agyClaudeSnap harness.PoolSnapshot) (*Engine, store.Paths) {
	t.Helper()
	base := t.TempDir()
	paths := store.Paths{
		ConfigDir: filepath.Join(base, "cfg"),
		StateDir:  filepath.Join(base, "state"),
	}
	cfg := fixtureConfig()
	inflight := store.NewInflightStore(paths)
	inflight.Now = func() time.Time { return now }

	reg := harness.NewRegistry(
		&stubAdapter{
			id:     harness.ClaudeHarnessID,
			name:   "Claude Code",
			binary: "claude",
			snaps:  []harness.PoolSnapshot{ccSnap},
		},
		&stubAdapter{
			id:     harness.AgyHarnessID,
			name:   "Antigravity",
			binary: "agy",
			snaps:  []harness.PoolSnapshot{agyGeminiSnap, agyClaudeSnap},
		},
	)

	eng := New(cfg, paths, reg, inflight)
	eng.Now = func() time.Time { return now }
	return eng, paths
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

func makeSnap(hID, pID string, weekly, burst, daysLeft float64, now time.Time) harness.PoolSnapshot {
	reset := now.Add(time.Duration(daysLeft * float64(24*time.Hour)))
	return harness.PoolSnapshot{
		HarnessID:     hID,
		PoolID:        pID,
		PoolLabel:     pID,
		WeeklyUsedPct: weekly,
		WeeklyResetAt: &reset,
		Burst5hPct:    burst,
		FetchedAt:     now.Add(-10 * time.Second),
		Source:        "stub",
		Stale:         false,
	}
}

func TestEngineOptionCAllEndToEndCases(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	coolGemini := makeSnap(harness.AgyHarnessID, harness.AgyGeminiPoolID, 20, 10, 3.5, now)
	coolAgyClaude := makeSnap(harness.AgyHarnessID, harness.AgyClaudePoolID, 10, 5, 3.5, now)

	// 1. Cool mid-week -> picks #1 (claude-code opus).
	t.Run("1 cool mid-week picks #1", func(t *testing.T) {
		eng, _ := newTestEnv(t, now, makeSnap("claude-code", "claude-main", 30, 10, 3.5, now), coolGemini, coolAgyClaude)
		res, err := eng.Pick(context.Background(), PickRequest{Prompt: "Debug race condition in auth"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if res.Harness != "claude-code" || res.Model != "opus" || res.ForcedFallback {
			t.Fatalf("unexpected pick: %+v", res)
		}
	})

	// 2. smart mid-week hot (80%, 3.5d left, critical=false) -> skips #1, picks #2 (antigravity gemini-4-neon).
	t.Run("2 smart hot non-critical picks #2", func(t *testing.T) {
		eng, _ := newTestEnv(t, now, makeSnap("claude-code", "claude-main", 80, 20, 3.5, now), coolGemini, coolAgyClaude)
		res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if res.Harness != "antigravity" || res.Model != "gemini-4-neon" || len(res.Skipped) != 1 {
			t.Fatalf("unexpected pick: %+v", res)
		}
	})

	// 3. smart mid-week hot (80%, 3.5d left, critical=true) -> overrides reserve, picks #1.
	t.Run("3 smart hot critical picks #1", func(t *testing.T) {
		eng, _ := newTestEnv(t, now, makeSnap("claude-code", "claude-main", 80, 20, 3.5, now), coolGemini, coolAgyClaude)
		res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard", Critical: true})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if res.Harness != "claude-code" || res.Model != "opus" {
			t.Fatalf("expected critical override #1, got %+v", res)
		}
	})

	// 4. Use-it-or-lose-it (80%, 0.3d left) -> expiring, picks #1.
	t.Run("4 use-it-or-lose-it picks #1", func(t *testing.T) {
		eng, _ := newTestEnv(t, now, makeSnap("claude-code", "claude-main", 80, 20, 0.3, now), coolGemini, coolAgyClaude)
		res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if res.Harness != "claude-code" || res.Model != "opus" {
			t.Fatalf("expected expiring #1, got %+v", res)
		}
	})

	// 5. 5h burst cap (92%, weekly=40%, critical=true) -> hard-blocks #1, picks #2.
	t.Run("5 burst cap hard-blocks #1 even when critical", func(t *testing.T) {
		eng, _ := newTestEnv(t, now, makeSnap("claude-code", "claude-main", 40, 92, 3.5, now), coolGemini, coolAgyClaude)
		res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard", Critical: true})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if res.Harness != "antigravity" || res.Model != "gemini-4-neon" {
			t.Fatalf("expected burst cap skip to #2, got %+v", res)
		}
	})

	// 6. spread early pace (60% on day 3 => 4.0d left) -> spills to #2.
	t.Run("6 spread early pace spills to #2", func(t *testing.T) {
		eng, _ := newTestEnv(t, now, makeSnap("claude-code", "claude-main", 60, 20, 4.0, now), coolGemini, coolAgyClaude)
		eng.Config.QuotaPolicy = "spread"
		res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if res.Harness != "antigravity" || res.Model != "gemini-4-neon" {
			t.Fatalf("expected spread spill to #2, got %+v", res)
		}
	})

	// 7. quality mid-week: 80% allows #1; 91% skips #1.
	t.Run("7 quality 80 allows and 91 skips", func(t *testing.T) {
		eng80, _ := newTestEnv(t, now, makeSnap("claude-code", "claude-main", 80, 20, 3.5, now), coolGemini, coolAgyClaude)
		eng80.Config.QuotaPolicy = "quality"
		res, err := eng80.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
		if err != nil || res.Harness != "claude-code" {
			t.Fatalf("quality 80%% expected #1, got %+v (err=%v)", res, err)
		}

		eng91, _ := newTestEnv(t, now, makeSnap("claude-code", "claude-main", 91, 20, 3.5, now), coolGemini, coolAgyClaude)
		eng91.Config.QuotaPolicy = "quality"
		res, err = eng91.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
		if err != nil || res.Harness != "antigravity" {
			t.Fatalf("quality 91%% expected #2, got %+v (err=%v)", res, err)
		}
	})

	// 8. Forced fallback when all eligible pools are blocked -> picks #1 eligible with forced_fallback: true.
	t.Run("8 forced fallback when all pools blocked", func(t *testing.T) {
		blockedCC := makeSnap("claude-code", "claude-main", 97, 95, 3.5, now)
		blockedGem := makeSnap("antigravity", "agy-gemini", 98, 92, 3.5, now)
		blocked3p := makeSnap("antigravity", "agy-claude", 96, 91, 3.5, now)
		eng, _ := newTestEnv(t, now, blockedCC, blockedGem, blocked3p)

		res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if !res.ForcedFallback || res.Harness != "claude-code" || res.Model != "opus" {
			t.Fatalf("expected forced fallback to #1 eligible, got %+v", res)
		}
	})

	// 9. Expired reset timestamp in cache -> treated as 0% fresh window.
	t.Run("9 expired reset timestamp treated as fresh 0%", func(t *testing.T) {
		past := now.Add(-1 * time.Hour)
		expiredCC := harness.PoolSnapshot{
			HarnessID:      "claude-code",
			PoolID:         "claude-main",
			WeeklyUsedPct:  99,
			WeeklyResetAt:  &past,
			Burst5hPct:     99,
			Burst5hResetAt: &past,
			FetchedAt:      now.Add(-2 * time.Hour),
			Source:         "claude-statusline",
		}
		eng, _ := newTestEnv(t, now, expiredCC, coolGemini, coolAgyClaude)
		res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if res.Harness != "claude-code" || res.Model != "opus" || res.ForcedFallback {
			t.Fatalf("expected fresh rolled-over #1, got %+v", res)
		}
	})
}

// 10. Parallel race test: 20 concurrent goroutines calling pick --reserve serialize cleanly via flock,
// accumulate in-flight counts without corruption, and trigger spill-over once effective usage crosses reserve threshold.
func TestEngineConcurrent20GoroutinesPickReserve(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	// Claude is at 70.5% mid-week (3.5d left). Each in-flight dispatch adds 1.5%:
	// - Dispatch 1: eff=70.5% (<75%) -> picks claude-code
	// - Dispatch 2: eff=72.0% (<75%) -> picks claude-code
	// - Dispatch 3: eff=73.5% (<75%) -> picks claude-code
	// - Dispatch 4+: eff>=75.0%, pace>=1.50 > 1.15 -> reserve -> spills to antigravity!
	ccSnap := makeSnap(harness.ClaudeHarnessID, harness.ClaudePoolID, 70.5, 10, 3.5, now)
	agyGemSnap := makeSnap(harness.AgyHarnessID, harness.AgyGeminiPoolID, 20, 5, 3.5, now)
	agyClaudeSnap := makeSnap(harness.AgyHarnessID, harness.AgyClaudePoolID, 10, 5, 3.5, now)

	eng, _ := newTestEnv(t, now, ccSnap, agyGemSnap, agyClaudeSnap)

	const workers = 20
	var wg sync.WaitGroup
	results := make([]*PickResult, workers)
	errs := make([]error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, err := eng.Pick(context.Background(), PickRequest{
				ExplicitLane: "hard",
				Reserve:      true,
			})
			results[idx] = res
			errs[idx] = err
		}(i)
	}
	wg.Wait()

	claudePicks := 0
	agyPicks := 0
	seenIDs := map[string]bool{}
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d failed: %v", i, errs[i])
		}
		r := results[i]
		if !r.Reserved || r.ReservationID == "" {
			t.Fatalf("goroutine %d missing reservation: %+v", i, r)
		}
		if seenIDs[r.ReservationID] {
			t.Fatalf("duplicate reservation ID %q", r.ReservationID)
		}
		seenIDs[r.ReservationID] = true

		switch r.Harness {
		case harness.ClaudeHarnessID:
			claudePicks++
		case harness.AgyHarnessID:
			agyPicks++
		}
	}

	if claudePicks != 3 || agyPicks != 17 {
		t.Fatalf("expected exact 3 claude picks before spill-over and 17 antigravity picks, got claude=%d agy=%d", claudePicks, agyPicks)
	}

	active, err := eng.Inflight.Active()
	if err != nil {
		t.Fatalf("Active: %v", err)
	}
	if len(active) != workers {
		t.Fatalf("expected %d persisted reservations without corruption, got %d", workers, len(active))
	}
}

func TestEngineReservationPersistsAcrossNewerTelemetrySnapshot(t *testing.T) {
	base := t.TempDir()
	paths := store.Paths{
		ConfigDir: filepath.Join(base, "cfg"),
		StateDir:  filepath.Join(base, "state"),
	}
	cfg := fixtureConfig()

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	inflight := store.NewInflightStore(paths)
	inflight.Now = func() time.Time { return now }

	cc := harness.NewClaudeCodeAdapter(paths, inflight)
	cc.Now = func() time.Time { return now }
	cc.ClaudeSettingsPath = filepath.Join(base, "missing-settings.json")

	// Seed Claude usage at 73.5% mid-week (3.5d left):
	// - 0 in-flight -> 73.5% (< 75% SmartReservePct) -> picks claude-code
	// - 1 in-flight -> 75.0% (>= 75% & pace > 1.15) -> reserve -> spills to antigravity
	reset7d := now.Add(84 * time.Hour).Unix()
	reset5h := now.Add(3 * time.Hour).Unix()
	statusline := func(weeklyPct float64) []byte {
		return []byte(fmt.Sprintf(
			`{"model":{"id":"claude-opus-5-5"},"rate_limits":{"five_hour":{"used_percentage":10,"resets_at":%d},"seven_day":{"used_percentage":%.1f,"resets_at":%d}}}`,
			reset5h, weeklyPct, reset7d,
		))
	}
	if err := cc.IngestStatusline(statusline(73.5)); err != nil {
		t.Fatalf("initial IngestStatusline: %v", err)
	}

	agyGem := makeSnap(harness.AgyHarnessID, harness.AgyGeminiPoolID, 20, 5, 3.5, now)
	agy3p := makeSnap(harness.AgyHarnessID, harness.AgyClaudePoolID, 10, 5, 3.5, now)
	reg := harness.NewRegistry(
		cc,
		&stubAdapter{
			id:     harness.AgyHarnessID,
			name:   "Antigravity",
			binary: "agy",
			snaps:  []harness.PoolSnapshot{agyGem, agy3p},
		},
	)

	eng := New(cfg, paths, reg, inflight)
	eng.Now = func() time.Time { return now }

	// 1. First pick --reserve selects claude-code and records a reservation.
	res1, err := eng.Pick(context.Background(), PickRequest{
		ExplicitLane: "hard",
		Reserve:      true,
	})
	if err != nil {
		t.Fatalf("first Pick: %v", err)
	}
	if res1.Harness != harness.ClaudeHarnessID || !res1.Reserved || res1.ReservationID == "" {
		t.Fatalf("expected reserved claude-code pick, got %+v", res1)
	}

	// 2. 100ms later, Claude Code statusLine redraws and writes a newer snapshot (CreatedAt < FetchedAt).
	now = now.Add(100 * time.Millisecond)
	if err := cc.IngestStatusline(statusline(73.5)); err != nil {
		t.Fatalf("redraw IngestStatusline: %v", err)
	}

	// Reservation MUST remain persisted in inflight.json.
	active, err := inflight.Active()
	if err != nil {
		t.Fatalf("Active after redraw: %v", err)
	}
	if len(active) != 1 || active[0].ID != res1.ReservationID {
		t.Fatalf("expected reservation %q to survive statusLine redraw, got %+v", res1.ReservationID, active)
	}

	// 3. Second pick MUST still count the active reservation (73.5% + 1.5% = 75.0% -> reserve) and spill to antigravity.
	res2, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
	if err != nil {
		t.Fatalf("second Pick after redraw: %v", err)
	}
	if res2.Harness != harness.AgyHarnessID {
		t.Fatalf("expected active reservation to push claude-main into reserve and spill to antigravity, got %+v", res2)
	}

	// 4. After explicit release, effective usage drops back to 73.5% and claude-code is picked again.
	if removed, err := inflight.Release(res1.ReservationID); err != nil || !removed {
		t.Fatalf("Release(%s) = (%v, %v), want (true, nil)", res1.ReservationID, removed, err)
	}
	res3, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
	if err != nil {
		t.Fatalf("third Pick after release: %v", err)
	}
	if res3.Harness != harness.ClaudeHarnessID {
		t.Fatalf("expected claude-code after releasing reservation, got %+v", res3)
	}

	// 5. Repeat with TTL expiry: reservation survives a statusLine redraw and only clears once ExpiresAt passes.
	res4, err := eng.Pick(context.Background(), PickRequest{
		ExplicitLane: "hard",
		Reserve:      true,
		TTL:          2 * time.Minute,
	})
	if err != nil || res4.Harness != harness.ClaudeHarnessID {
		t.Fatalf("fourth Pick with 2m TTL: res=%+v err=%v", res4, err)
	}
	now = now.Add(100 * time.Millisecond)
	if err := cc.IngestStatusline(statusline(73.5)); err != nil {
		t.Fatalf("redraw2 IngestStatusline: %v", err)
	}
	res5, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
	if err != nil || res5.Harness != harness.AgyHarnessID {
		t.Fatalf("expected spill-over while 2m reservation is active after redraw, got res=%+v err=%v", res5, err)
	}
	// Advance past 2m TTL -> reservation expires and claude-code is eligible again.
	now = now.Add(3 * time.Minute)
	res6, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
	if err != nil || res6.Harness != harness.ClaudeHarnessID {
		t.Fatalf("expected claude-code after TTL expiry, got res=%+v err=%v", res6, err)
	}
}

func TestEngineCatalogDriftValidationAndExtraModels(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	hotCC := makeSnap("claude-code", "claude-main", 85, 10, 3.5, now)
	coolGem := makeSnap("antigravity", "agy-gemini", 20, 5, 3.5, now)
	cool3p := makeSnap("antigravity", "agy-claude", 10, 5, 3.5, now)

	t.Run("missing model in non-empty catalog is skipped with warning", func(t *testing.T) {
		eng, paths := newTestEnv(t, now, hotCC, coolGem, cool3p)
		// Write a non-empty antigravity catalog that does NOT contain "gemini-4-neon", only "claude-opus-5-5".
		err := harness.SaveModelCatalog(paths, harness.AgyHarnessID, now, []harness.ModelSpec{
			{ID: "claude-opus-5-5", Label: "Claude Opus 5.5", PoolID: harness.AgyClaudePoolID, Efforts: []string{"high"}, RawModelIDs: map[string]string{"high": "claude-opus-5-5-high"}},
		}, nil)
		if err != nil {
			t.Fatalf("SaveModelCatalog: %v", err)
		}

		res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if res.Harness != "antigravity" || res.Model != "claude-opus-5-5" {
			t.Fatalf("expected drifted gemini-4-neon skipped to claude-opus-5-5, got %+v", res)
		}
		if len(res.Skipped) != 2 {
			t.Fatalf("expected 2 skipped candidates (claude hot + gemini drifted), got %+v", res.Skipped)
		}
		if len(res.Warnings) == 0 {
			t.Fatalf("expected drift warning in PickResult.Warnings")
		}

		driftWarns := CheckCatalogDrift(eng.Config, map[string][]harness.ModelSpec{
			harness.AgyHarnessID: {{ID: "claude-opus-5-5", PoolID: harness.AgyClaudePoolID}},
		})
		if len(driftWarns) == 0 {
			t.Fatalf("expected CheckCatalogDrift to report missing models")
		}
	})

	t.Run("extra_models passes drift validation", func(t *testing.T) {
		eng, paths := newTestEnv(t, now, hotCC, coolGem, cool3p)
		hc := eng.Config.Harnesses[harness.AgyHarnessID]
		hc.ExtraModels = []string{"gemini-4-neon"}
		eng.Config.Harnesses[harness.AgyHarnessID] = hc

		if err := harness.SaveModelCatalog(paths, harness.AgyHarnessID, now, []harness.ModelSpec{
			{ID: "claude-opus-5-5", Label: "Claude Opus 5.5", PoolID: harness.AgyClaudePoolID},
		}, nil); err != nil {
			t.Fatalf("SaveModelCatalog: %v", err)
		}

		res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if res.Harness != "antigravity" || res.Model != "gemini-4-neon" {
			t.Fatalf("expected extra_models entry gemini-4-neon to pass validation, got %+v", res)
		}
	})

	t.Run("missing or empty catalog fails open", func(t *testing.T) {
		eng, _ := newTestEnv(t, now, hotCC, coolGem, cool3p)
		// No catalog file written on disk -> must fail open and pick gemini-4-neon.
		res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if res.Harness != "antigravity" || res.Model != "gemini-4-neon" {
			t.Fatalf("expected missing catalog to fail open, got %+v", res)
		}
	})
}

func TestEngineCallerFiltersNoEligibleAndTTLPrecedence(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	coolCC := makeSnap("claude-code", "claude-main", 20, 5, 3.5, now)
	coolGem := makeSnap("antigravity", "agy-gemini", 20, 5, 3.5, now)
	cool3p := makeSnap("antigravity", "agy-claude", 20, 5, 3.5, now)

	eng, _ := newTestEnv(t, now, coolCC, coolGem, cool3p)

	// --harness antigravity + --exclude antigravity:gemini-4-neon -> skips claude-code & gemini-4-neon, picks claude-opus-5-5.
	res, err := eng.Pick(context.Background(), PickRequest{
		ExplicitLane:  "hard",
		HarnessFilter: []string{"antigravity"},
		ExcludeFilter: []string{"antigravity:gemini-4-neon"},
		Reserve:       true,
	})
	if err != nil {
		t.Fatalf("Pick with filters: %v", err)
	}
	if res.Harness != "antigravity" || res.Model != "claude-opus-5-5" {
		t.Fatalf("expected claude-opus-5-5, got %+v", res)
	}
	if len(res.Skipped) != 2 {
		t.Fatalf("expected 2 skipped candidates recorded, got %+v", res.Skipped)
	}

	// Verify per-lane default reserve_ttl for hard = 15m was used.
	active, _ := eng.Inflight.Active()
	if len(active) != 1 || active[0].ExpiresAt.Sub(active[0].CreatedAt) != 15*time.Minute {
		t.Fatalf("expected hard lane 15m TTL, got %+v", active)
	}

	// Explicit --ttl overrides lane reserve_ttl.
	res2, err := eng.Pick(context.Background(), PickRequest{
		ExplicitLane: "quick",
		Reserve:      true,
		TTL:          45 * time.Second,
	})
	if err != nil {
		t.Fatalf("Pick with --ttl: %v", err)
	}
	active, _ = eng.Inflight.Active()
	var foundTTL time.Duration
	for _, r := range active {
		if r.ID == res2.ReservationID {
			foundTTL = r.ExpiresAt.Sub(r.CreatedAt)
		}
	}
	if foundTTL != 45*time.Second {
		t.Fatalf("expected explicit --ttl 45s override, got %v", foundTTL)
	}

	// Filtering out ALL candidates must return ErrNoEligibleFallback (never forced fallback!).
	_, err = eng.Pick(context.Background(), PickRequest{
		ExplicitLane:  "hard",
		ExcludeFilter: []string{"claude-code", "antigravity"},
	})
	if !errors.Is(err, ErrNoEligibleFallback) {
		t.Fatalf("expected ErrNoEligibleFallback, got %v", err)
	}

	// Unknown --harness returns ErrUnknownHarness.
	_, err = eng.Pick(context.Background(), PickRequest{
		ExplicitLane:  "hard",
		HarnessFilter: []string{"does-not-exist"},
	})
	if !errors.Is(err, ErrUnknownHarness) {
		t.Fatalf("expected ErrUnknownHarness, got %v", err)
	}
}

func TestEngineSimulateHasZeroDiskSideEffects(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	eng, paths := newTestEnv(t, now,
		makeSnap("claude-code", "claude-main", 10, 5, 3.5, now),
		makeSnap("antigravity", "agy-gemini", 10, 5, 3.5, now),
		makeSnap("antigravity", "agy-claude", 10, 5, 3.5, now),
	)

	res, err := eng.Simulate(context.Background(), SimulateRequest{
		Prompt:   "Debug race condition in auth middleware",
		Policy:   "smart",
		Critical: false,
		Pools: map[string]SimulatedPool{
			"claude-main": {Used: 80, DaysLeft: 3.5, Burst5h: 20},
			"agy-gemini":  {Used: 25, DaysLeft: 4.0, Burst5h: 10},
		},
	})
	if err != nil {
		t.Fatalf("Simulate: %v", err)
	}
	if res.Lane != "hard" || res.Harness != "antigravity" || res.Model != "gemini-4-neon" || res.Reserved {
		t.Fatalf("unexpected simulate result: %+v", res)
	}
	if _, err := os.Stat(paths.InflightFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Simulate must not write inflight.json, stat err=%v", err)
	}
	if _, err := os.Stat(paths.AuditFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Simulate must not write audit.jsonl, stat err=%v", err)
	}
}

type stubFallbackClassifier struct {
	res classifier.ClassifyResult
}

func (s *stubFallbackClassifier) Classify(_ context.Context, _ classifier.ClassifyRequest, _ []config.Lane, _ string) (classifier.ClassifyResult, error) {
	return s.res, nil
}

func TestEnginePickSurfacesClassifierFallbackWarnings(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	coolCC := makeSnap("claude-code", "claude-main", 20, 5, 3.5, now)
	coolGem := makeSnap("antigravity", "agy-gemini", 20, 5, 3.5, now)
	cool3p := makeSnap("antigravity", "agy-claude", 20, 5, 3.5, now)

	t.Run("timeout fallback reason appended to warnings", func(t *testing.T) {
		eng, _ := newTestEnv(t, now, coolCC, coolGem, cool3p)
		eng.Config.Classifier.Mode = "system_one"
		eng.Config.Classifier.SystemOne.ActiveModel = "kev"
		eng.Classifier = &stubFallbackClassifier{
			res: classifier.ClassifyResult{
				LaneID:         "hard",
				MatchedTags:    []string{"deadlock"},
				ClassifierUsed: "deterministic",
				FallbackReason: "system_one HTTP request timed out after 6000ms",
			},
		}

		res, err := eng.Pick(context.Background(), PickRequest{Prompt: "Debug deadlock"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		if res.ClassifierFallbackReason != "system_one HTTP request timed out after 6000ms" {
			t.Fatalf("unexpected ClassifierFallbackReason: %q", res.ClassifierFallbackReason)
		}
		joined := strings.Join(res.Warnings, "\n")
		if !strings.Contains(joined, "timed out after 6000ms") {
			t.Fatalf("expected timeout fallback reason in Warnings, got %v", res.Warnings)
		}
		if strings.Contains(joined, "--start") {
			t.Fatalf("timeout fallback should not suggest --start, got %v", res.Warnings)
		}
	})

	t.Run("local connection refused includes start hint", func(t *testing.T) {
		eng, _ := newTestEnv(t, now, coolCC, coolGem, cool3p)
		eng.Config.Classifier.Mode = "system_one"
		eng.Config.Classifier.SystemOne.ActiveModel = "kev"
		eng.Config.Classifier.SystemOne.Endpoint = "http://127.0.0.1:8009/v1/systemone"
		eng.Classifier = &stubFallbackClassifier{
			res: classifier.ClassifyResult{
				LaneID:         "hard",
				MatchedTags:    []string{"deadlock"},
				ClassifierUsed: "deterministic",
				FallbackReason: `system_one HTTP request failed: Post "http://127.0.0.1:8009/v1/systemone": dial tcp 127.0.0.1:8009: connect: connection refused`,
			},
		}

		res, err := eng.Pick(context.Background(), PickRequest{Prompt: "Debug deadlock"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		joined := strings.Join(res.Warnings, "\n")
		if !strings.Contains(joined, "connection refused") {
			t.Fatalf("expected connection refused in Warnings, got %v", res.Warnings)
		}
		if !strings.Contains(joined, "model-buddy setup system-one kev --start") {
			t.Fatalf("expected actionable kev --start hint in Warnings, got %v", res.Warnings)
		}
	})

	t.Run("hosted connection refused omits local start hint", func(t *testing.T) {
		eng, _ := newTestEnv(t, now, coolCC, coolGem, cool3p)
		eng.Config.Classifier.Mode = "system_one"
		eng.Config.Classifier.SystemOne.ActiveModel = "jev-api"
		eng.Config.Classifier.SystemOne.Endpoint = "https://api.typesafe.ai/v1/systemone"
		eng.Classifier = &stubFallbackClassifier{
			res: classifier.ClassifyResult{
				LaneID:         "hard",
				MatchedTags:    []string{"deadlock"},
				ClassifierUsed: "deterministic",
				FallbackReason: `system_one HTTP request failed: dial tcp 203.0.113.10:443: connect: connection refused`,
			},
		}

		res, err := eng.Pick(context.Background(), PickRequest{Prompt: "Debug deadlock"})
		if err != nil {
			t.Fatalf("Pick: %v", err)
		}
		joined := strings.Join(res.Warnings, "\n")
		if !strings.Contains(joined, "connection refused") {
			t.Fatalf("expected connection refused in Warnings, got %v", res.Warnings)
		}
		if strings.Contains(joined, "--start") {
			t.Fatalf("hosted jev-api should not include local --start hint, got %v", res.Warnings)
		}
	})
}

func TestEnginePickWritesAuditLogAndFailOpen(t *testing.T) {
	now := time.Date(2026, 12, 19, 14, 0, 0, 0, time.UTC)
	coolCC := makeSnap("claude-code", "claude-main", 30, 10, 3.5, now)
	hotCC := makeSnap("claude-code", "claude-main", 82, 20, 3.5, now)
	coolGem := makeSnap("antigravity", "agy-gemini", 25, 12, 3.5, now)
	cool3p := makeSnap("antigravity", "agy-claude", 15, 5, 3.5, now)

	t.Run("logs normal, fallback, critical, and error decisions with pool snapshots", func(t *testing.T) {
		eng, paths := newTestEnv(t, now, coolCC, coolGem, cool3p)

		// 1. Normal reserved pick.
		res1, err := eng.Pick(context.Background(), PickRequest{
			Prompt:  "Debug race condition in OAuth middleware",
			Reserve: true,
		})
		if err != nil {
			t.Fatalf("normal Pick: %v", err)
		}

		// 2. Fallback pick when Claude runs hot (non-critical).
		engHot, _ := newTestEnv(t, now, hotCC, coolGem, cool3p)
		engHot.Paths = paths
		engHot.Audit = store.NewAuditStore(paths)
		engHot.Now = func() time.Time { return now.Add(1 * time.Minute) }
		res2, err := engHot.Pick(context.Background(), PickRequest{
			Prompt: "Debug deadlock in worker pool",
		})
		if err != nil {
			t.Fatalf("fallback Pick: %v", err)
		}

		// 3. Critical override pick when Claude runs hot.
		engHot.Now = func() time.Time { return now.Add(2 * time.Minute) }
		res3, err := engHot.Pick(context.Background(), PickRequest{
			Prompt:   "Critical security incident in auth",
			Critical: true,
		})
		if err != nil {
			t.Fatalf("critical Pick: %v", err)
		}

		// 4. Error pick (no_eligible_fallback).
		engHot.Now = func() time.Time { return now.Add(3 * time.Minute) }
		_, err = engHot.Pick(context.Background(), PickRequest{
			Prompt:        "Fix bug",
			ExplicitLane:  "hard",
			ExcludeFilter: []string{"claude-code", "antigravity"},
		})
		if !errors.Is(err, ErrNoEligibleFallback) {
			t.Fatalf("expected ErrNoEligibleFallback, got %v", err)
		}

		// Verify audit log contents (newest first).
		list, err := store.NewAuditStore(paths).List(store.AuditFilter{Limit: 20})
		if err != nil {
			t.Fatalf("AuditStore.List: %v", err)
		}
		if list.Total != 4 || len(list.Entries) != 4 {
			t.Fatalf("expected 4 audit entries, got total=%d len=%d", list.Total, len(list.Entries))
		}
		if list.Summary.Fallbacks != 1 || list.Summary.Errors != 1 {
			t.Fatalf("expected summary fallbacks=1 errors=1, got %+v", list.Summary)
		}

		// Index 0: error entry.
		errEntry := list.Entries[0]
		if !strings.Contains(errEntry.Error, "no_eligible_fallback") || errEntry.Lane != "hard" || errEntry.LaneName != "Hard / Deep Work" {
			t.Fatalf("unexpected error audit entry: %+v", errEntry)
		}
		if errEntry.PoolSnapshot != nil {
			t.Fatalf("expected nil PoolSnapshot on error entry, got %+v", errEntry.PoolSnapshot)
		}
		if len(errEntry.Skipped) != 3 {
			t.Fatalf("expected 3 skipped candidates captured on ErrNoEligibleFallback, got %+v", errEntry.Skipped)
		}

		// Index 1: critical override.
		critEntry := list.Entries[1]
		if !critEntry.Critical || critEntry.Harness != res3.Harness || critEntry.Model != res3.Model {
			t.Fatalf("unexpected critical audit entry: %+v", critEntry)
		}
		if critEntry.PoolSnapshot == nil || critEntry.PoolSnapshot.PoolID != "claude-main" || critEntry.PoolSnapshot.WeeklyUsedPct != 82 {
			t.Fatalf("unexpected critical PoolSnapshot: %+v", critEntry.PoolSnapshot)
		}

		// Index 2: fallback entry.
		fbEntry := list.Entries[2]
		if fbEntry.Harness != res2.Harness || fbEntry.Model != res2.Model || len(fbEntry.Skipped) != 1 {
			t.Fatalf("unexpected fallback audit entry: %+v", fbEntry)
		}
		if fbEntry.PoolSnapshot == nil || fbEntry.PoolSnapshot.PoolID != "agy-gemini" || fbEntry.PoolSnapshot.WeeklyUsedPct != 25 {
			t.Fatalf("unexpected fallback PoolSnapshot: %+v", fbEntry.PoolSnapshot)
		}

		// Index 3: normal reserved pick.
		normEntry := list.Entries[3]
		if normEntry.Harness != res1.Harness || !normEntry.Reserved || normEntry.ReservationID != res1.ReservationID {
			t.Fatalf("unexpected normal audit entry: %+v", normEntry)
		}
		if normEntry.QuotaPolicy != "smart" || normEntry.PoolSnapshot == nil || normEntry.PoolSnapshot.PoolID != "claude-main" {
			t.Fatalf("unexpected normal audit metadata/snapshot: %+v", normEntry)
		}
	})

	t.Run("audit write failure fails open without breaking Pick", func(t *testing.T) {
		eng, paths := newTestEnv(t, now, coolCC, coolGem, cool3p)
		// Create a directory at audit.jsonl path so Append fails.
		if err := os.MkdirAll(paths.AuditFile(), 0700); err != nil {
			t.Fatalf("mkdir blocking audit.jsonl: %v", err)
		}

		res, err := eng.Pick(context.Background(), PickRequest{Prompt: "Debug race condition"})
		if err != nil {
			t.Fatalf("Pick must fail open when audit write fails, got err=%v", err)
		}
		if res.Harness != "claude-code" || res.Model != "opus" {
			t.Fatalf("unexpected Pick result on fail-open: %+v", res)
		}
	})
}

func TestPickExplicitLaneKeywordWarningAndUnknownLane(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	coolGemini := makeSnap(harness.AgyHarnessID, harness.AgyGeminiPoolID, 20, 10, 3.5, now)
	coolAgyClaude := makeSnap(harness.AgyHarnessID, harness.AgyClaudePoolID, 10, 5, 3.5, now)
	eng, _ := newTestEnv(t, now, makeSnap("claude-code", "claude-main", 30, 10, 3.5, now), coolGemini, coolAgyClaude)

	res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "deep"})
	if err != nil {
		t.Fatalf("Pick: %v", err)
	}
	if res.Lane != "hard" || res.Classifier != "explicit" || res.ClassifierFallbackReason != "" {
		t.Fatalf("unexpected result: %+v", res)
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, `unknown lane "deep"; matched lane "hard" by keyword`) {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing keyword warning: %v", res.Warnings)
	}
	entries, err := store.NewAuditStore(eng.Paths).List(store.AuditFilter{})
	if err != nil {
		t.Fatalf("audit list: %v", err)
	}
	auditHas := false
	for _, e := range entries.Entries {
		for _, w := range e.Warnings {
			if strings.Contains(w, "matched lane") {
				auditHas = true
			}
		}
	}
	if !auditHas {
		t.Fatalf("audit entry missing warning: %+v", entries)
	}

	_, err = eng.Pick(context.Background(), PickRequest{ExplicitLane: "nonexistent"})
	if !errors.Is(err, classifier.ErrUnknownLane) || !strings.Contains(err.Error(), "available:") {
		t.Fatalf("expected ErrUnknownLane with available, got %v", err)
	}
}
