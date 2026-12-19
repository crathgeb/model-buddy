package quota

import (
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/store"
)

func TestOptionCPacingEdgeCases(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	resetIn := func(days float64) *time.Time {
		ts := now.Add(time.Duration(days * float64(24*time.Hour)))
		return &ts
	}

	// 1. Cool mid-week -> selects #1.
	t.Run("cool mid-week", func(t *testing.T) {
		st := Evaluate(harness.PoolSnapshot{
			HarnessID:     "claude-code",
			PoolID:        "claude-main",
			WeeklyUsedPct: 30,
			WeeklyResetAt: resetIn(3.5),
			Burst5hPct:    15,
			FetchedAt:     now,
			Source:        "claude-statusline",
		}, now, nil)
		if st.Level != LevelCool {
			t.Fatalf("level = %q, want %q", st.Level, LevelCool)
		}
		if skip, _ := ShouldSkip(st, "smart", false); skip {
			t.Fatalf("expected cool pool not to skip")
		}
	})

	// 2. smart mid-week hot (80%, 3.5d left, critical=false) -> reserve, skips #1.
	t.Run("smart mid-week hot non-critical", func(t *testing.T) {
		st := Evaluate(harness.PoolSnapshot{
			HarnessID:     "claude-code",
			PoolID:        "claude-main",
			WeeklyUsedPct: 80,
			WeeklyResetAt: resetIn(3.5),
			Burst5hPct:    20,
			FetchedAt:     now,
			Source:        "claude-statusline",
		}, now, nil)
		if st.Level != LevelReserve {
			t.Fatalf("level = %q, want %q (pace=%.2f)", st.Level, LevelReserve, st.Pace)
		}
		if skip, _ := ShouldSkip(st, "smart", false); !skip {
			t.Fatalf("expected smart non-critical to skip reserve pool")
		}
	})

	// 3. smart mid-week hot (80%, 3.5d left, critical=true) -> overrides reserve, picks #1.
	t.Run("smart mid-week hot critical override", func(t *testing.T) {
		st := Evaluate(harness.PoolSnapshot{
			HarnessID:     "claude-code",
			PoolID:        "claude-main",
			WeeklyUsedPct: 80,
			WeeklyResetAt: resetIn(3.5),
			Burst5hPct:    20,
			FetchedAt:     now,
			Source:        "claude-statusline",
		}, now, nil)
		if st.Level != LevelReserve {
			t.Fatalf("level = %q, want %q", st.Level, LevelReserve)
		}
		if skip, _ := ShouldSkip(st, "smart", true); skip {
			t.Fatalf("expected critical=true to override reserve")
		}
	})

	// 4. Use-it-or-lose-it (80%, 0.3d left, pace <= 1.0) -> expiring, picks #1.
	t.Run("use-it-or-lose-it expiring", func(t *testing.T) {
		st := Evaluate(harness.PoolSnapshot{
			HarnessID:     "claude-code",
			PoolID:        "claude-main",
			WeeklyUsedPct: 80,
			WeeklyResetAt: resetIn(0.3),
			Burst5hPct:    20,
			FetchedAt:     now,
			Source:        "claude-statusline",
		}, now, nil)
		if st.Level != LevelExpiring {
			t.Fatalf("level = %q, want %q (daysLeft=%.2f, pace=%.2f)", st.Level, LevelExpiring, st.DaysLeft, st.Pace)
		}
		for _, policy := range []string{"spread", "smart", "quality"} {
			if skip, _ := ShouldSkip(st, policy, false); skip {
				t.Errorf("policy %q unexpectedly skipped expiring pool", policy)
			}
		}
	})

	// 5. 5h burst cap (burst5h=92%, weekly=40%, critical=true) -> hard-blocks #1.
	t.Run("5h burst cap hard block even if critical", func(t *testing.T) {
		st := Evaluate(harness.PoolSnapshot{
			HarnessID:     "claude-code",
			PoolID:        "claude-main",
			WeeklyUsedPct: 40,
			WeeklyResetAt: resetIn(3.5),
			Burst5hPct:    92,
			FetchedAt:     now,
			Source:        "claude-statusline",
		}, now, nil)
		if st.Level != LevelBlocked || st.Label != "5h burst full" {
			t.Fatalf("got (%q, %q), want (blocked, '5h burst full')", st.Level, st.Label)
		}
		for _, policy := range []string{"spread", "smart", "quality"} {
			if skip, _ := ShouldSkip(st, policy, true); !skip {
				t.Errorf("policy %q failed to hard-block 5h burst cap with critical=true", policy)
			}
		}
	})

	// 6. spread early pace (60% on day 3 => 4d left, pace > 1.15, critical=false) -> hot, spills to #2.
	t.Run("spread early pace spills", func(t *testing.T) {
		st := Evaluate(harness.PoolSnapshot{
			HarnessID:     "claude-code",
			PoolID:        "claude-main",
			WeeklyUsedPct: 60,
			WeeklyResetAt: resetIn(4.0),
			Burst5hPct:    20,
			FetchedAt:     now,
			Source:        "claude-statusline",
		}, now, nil)
		if st.Level != LevelHot {
			t.Fatalf("level = %q, want %q (pace=%.2f)", st.Level, LevelHot, st.Pace)
		}
		if skip, _ := ShouldSkip(st, "spread", false); !skip {
			t.Fatalf("expected spread non-critical to skip hot pool")
		}
		if skip, _ := ShouldSkip(st, "spread", true); skip {
			t.Fatalf("expected spread critical=true to allow hot pool")
		}
		if skip, _ := ShouldSkip(st, "smart", false); skip {
			t.Fatalf("expected smart to allow hot pool below 75%%")
		}
	})

	// 7. quality mid-week (80% -> allows #1; 91% -> skips #1).
	t.Run("quality mid-week 80 allows and 91 skips", func(t *testing.T) {
		st80 := Evaluate(harness.PoolSnapshot{
			HarnessID:     "claude-code",
			PoolID:        "claude-main",
			WeeklyUsedPct: 80,
			WeeklyResetAt: resetIn(3.5),
			FetchedAt:     now,
			Source:        "claude-statusline",
		}, now, nil)
		if skip, _ := ShouldSkip(st80, "quality", false); skip {
			t.Fatalf("quality at 80%% should allow #1")
		}

		st91 := Evaluate(harness.PoolSnapshot{
			HarnessID:     "claude-code",
			PoolID:        "claude-main",
			WeeklyUsedPct: 91,
			WeeklyResetAt: resetIn(3.5),
			FetchedAt:     now,
			Source:        "claude-statusline",
		}, now, nil)
		if skip, _ := ShouldSkip(st91, "quality", false); !skip {
			t.Fatalf("quality at 91%% should skip #1")
		}
	})

	// 9. Expired resets_at timestamp in cache -> treated as 0% fresh window.
	t.Run("expired reset timestamp treated as 0% fresh window", func(t *testing.T) {
		past := now.Add(-10 * time.Minute)
		st := Evaluate(harness.PoolSnapshot{
			HarnessID:      "claude-code",
			PoolID:         "claude-main",
			WeeklyUsedPct:  98,
			WeeklyResetAt:  &past,
			Burst5hPct:     96,
			Burst5hResetAt: &past,
			FetchedAt:      now.Add(-20 * time.Minute),
			Source:         "claude-statusline",
		}, now, nil)
		if st.EffectiveWeekly != 0 || st.EffectiveBurst5h != 0 {
			t.Fatalf("expected rolled-over 0%%/0%%, got weekly=%.1f%% burst=%.1f%%", st.EffectiveWeekly, st.EffectiveBurst5h)
		}
		if st.Level != LevelCool {
			t.Fatalf("level = %q, want %q", st.Level, LevelCool)
		}
		if skip, _ := ShouldSkip(st, "smart", false); skip {
			t.Fatalf("expected rolled-over window not to skip")
		}
	})

	// In-flight weighting counts ALL active reservations regardless of snapshot fetched_at.
	t.Run("in-flight weighting counts active reservations before and after snapshot fetched_at", func(t *testing.T) {
		fetchedAt := now.Add(-100 * time.Millisecond)
		reservations := []store.Reservation{
			// Created before newer telemetry arrived (created_at <= fetched_at): MUST still be counted!
			{ID: "res_before_snap", Harness: "claude-code", Pool: "claude-main", CreatedAt: fetchedAt.Add(-100 * time.Millisecond), ExpiresAt: now.Add(10 * time.Minute)},
			// Created at exact snapshot timestamp (created_at == fetched_at): MUST still be counted!
			{ID: "res_equal_snap", Harness: "claude-code", Pool: "claude-main", CreatedAt: fetchedAt, ExpiresAt: now.Add(10 * time.Minute)},
			// Created after snapshot timestamp: counted
			{ID: "res_after_snap", Harness: "claude-code", Pool: "claude-main", CreatedAt: fetchedAt.Add(50 * time.Millisecond), ExpiresAt: now.Add(10 * time.Minute)},
			// Expired reservation: NOT counted
			{ID: "res_expired", Harness: "claude-code", Pool: "claude-main", CreatedAt: now.Add(-20 * time.Minute), ExpiresAt: now.Add(-1 * time.Second)},
		}
		snap := harness.PoolSnapshot{
			HarnessID:     "claude-code",
			PoolID:        "claude-main",
			WeeklyUsedPct: 70.5,
			WeeklyResetAt: resetIn(3.5),
			Burst5hPct:    10,
			FetchedAt:     fetchedAt,
			Source:        "claude-statusline",
		}
		st := Evaluate(snap, now, reservations)
		if st.InFlightCount != 3 {
			t.Fatalf("InFlightCount = %d, want 3 (all non-expired regardless of FetchedAt)", st.InFlightCount)
		}
		if st.EffectiveWeekly != 75.0 || st.EffectiveBurst5h != 22.0 {
			t.Fatalf("effective = (%.1f%%, %.1f%%), want (75.0%%, 22.0%%)", st.EffectiveWeekly, st.EffectiveBurst5h)
		}
		if st.Level != LevelReserve {
			t.Fatalf("level = %q, want %q", st.Level, LevelReserve)
		}

		// Once clock advances past ExpiresAt, active count drops to 0.
		afterExpiry := now.Add(11 * time.Minute)
		stExpired := Evaluate(snap, afterExpiry, reservations)
		if stExpired.InFlightCount != 0 {
			t.Fatalf("InFlightCount after expiry = %d, want 0", stExpired.InFlightCount)
		}
		if stExpired.EffectiveWeekly != 70.5 || stExpired.EffectiveBurst5h != 10.0 {
			t.Fatalf("effective after expiry = (%.1f%%, %.1f%%), want (70.5%%, 10.0%%)", stExpired.EffectiveWeekly, stExpired.EffectiveBurst5h)
		}
	})

	// Fail-open when telemetry is missing or stale.
	t.Run("fail open on missing or stale telemetry", func(t *testing.T) {
		staleBlocked := Evaluate(harness.PoolSnapshot{
			HarnessID:     "claude-code",
			PoolID:        "claude-main",
			WeeklyUsedPct: 98,
			WeeklyResetAt: resetIn(3.5),
			FetchedAt:     now.Add(-8 * time.Hour),
			Source:        "claude-statusline",
			Stale:         true,
		}, now, nil)
		if skip, _ := ShouldSkip(staleBlocked, "smart", false); skip {
			t.Fatalf("stale snapshot should fail open and not skip")
		}

		missing := Evaluate(harness.PoolSnapshot{
			HarnessID: "claude-code",
			PoolID:    "claude-main",
			Source:    "none",
			Stale:     true,
		}, now, nil)
		if skip, _ := ShouldSkip(missing, "spread", false); skip {
			t.Fatalf("missing snapshot should fail open and not skip")
		}
	})
}
