package quota

import (
	"fmt"
	"time"

	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/store"
)

// Option C pacing constants from docs/spec.md §5.1.
const (
	WeeklyWindow            = 7 * 24 * time.Hour
	MinElapsedFrac          = 0.08
	PaceHotThreshold        = 1.15
	SmartReservePct         = 75.0
	QualityCapPct           = 90.0
	HardBlockWeeklyPct      = 95.0
	BurstWarnPct            = 75.0
	BurstBlockPct           = 90.0
	ExpiringWindow          = 24 * time.Hour
	InFlightWeeklyWeightPct = 1.5
	InFlightBurstWeightPct  = 4.0
)

// Pool level classifications.
const (
	LevelBlocked  = "blocked"
	LevelExpiring = "expiring"
	LevelReserve  = "reserve"
	LevelHot      = "hot"
	LevelCool     = "cool"
)

// PoolState holds the Option C evaluated quota metrics and pace classification for a pool.
type PoolState struct {
	HarnessID        string     `json:"harness_id"`
	PoolID           string     `json:"pool_id"`
	PoolLabel        string     `json:"pool_label"`
	WeeklyUsedPct    float64    `json:"weekly_used_pct"`
	EffectiveWeekly  float64    `json:"effective_weekly_pct"`
	WeeklyResetAt    *time.Time `json:"weekly_reset_at,omitempty"`
	Burst5hPct       float64    `json:"burst_5h_pct"`
	EffectiveBurst5h float64    `json:"effective_burst_5h_pct"`
	Burst5hResetAt   *time.Time `json:"burst_5h_reset_at,omitempty"`
	InFlightCount    int        `json:"inflight_count"`
	DaysLeft         float64    `json:"days_left"`
	ElapsedFrac      float64    `json:"elapsed_frac"`
	Pace             float64    `json:"pace"`
	Level            string     `json:"level"`
	Label            string     `json:"label"`
	Source           string     `json:"source"`
	FetchedAt        time.Time  `json:"fetched_at"`
	Stale            bool       `json:"stale"`
}

// Evaluate computes the Option C PoolState for snapshot s at time now, incorporating
// active non-superseded in-flight reservations.
func Evaluate(s harness.PoolSnapshot, now time.Time, reservations []store.Reservation) PoolState {
	now = now.UTC()

	weeklyUsed := clamp(s.WeeklyUsedPct, 0, 100)
	var weeklyReset *time.Time
	if s.WeeklyResetAt != nil {
		t := s.WeeklyResetAt.UTC()
		if now.After(t) {
			weeklyUsed = 0
			weeklyReset = nil
		} else {
			weeklyReset = &t
		}
	}

	burstUsed := clamp(s.Burst5hPct, 0, 100)
	var burstReset *time.Time
	if s.Burst5hResetAt != nil {
		t := s.Burst5hResetAt.UTC()
		if now.After(t) {
			burstUsed = 0
			burstReset = nil
		} else {
			burstReset = &t
		}
	}

	if s.Source == "none" {
		weeklyUsed = 0
		burstUsed = 0
		weeklyReset = nil
		burstReset = nil
	}

	inFlight := store.CountActiveForPool(reservations, s.HarnessID, s.PoolID, now, s.FetchedAt, s.Source)
	effWeekly := clamp(weeklyUsed+float64(inFlight)*InFlightWeeklyWeightPct, 0, 100)
	effBurst := clamp(burstUsed+float64(inFlight)*InFlightBurstWeightPct, 0, 100)

	var daysLeft float64
	var elapsedFrac float64
	var pace float64

	if weeklyReset == nil {
		daysLeft = 7.0
		elapsedFrac = MinElapsedFrac
		if effWeekly == 0 {
			pace = 0.0
		} else {
			pace = (effWeekly / 100.0) / elapsedFrac
		}
	} else {
		rem := weeklyReset.Sub(now)
		if rem < 0 {
			rem = 0
		}
		daysLeft = rem.Hours() / 24.0
		elapsedFrac = clamp(float64(WeeklyWindow-rem)/float64(WeeklyWindow), MinElapsedFrac, 1.0)
		if effWeekly == 0 {
			pace = 0.0
		} else {
			pace = (effWeekly / 100.0) / elapsedFrac
		}
	}

	level, label := classifyPool(effWeekly, effBurst, daysLeft, pace)

	return PoolState{
		HarnessID:        s.HarnessID,
		PoolID:           s.PoolID,
		PoolLabel:        s.PoolLabel,
		WeeklyUsedPct:    weeklyUsed,
		EffectiveWeekly:  effWeekly,
		WeeklyResetAt:    weeklyReset,
		Burst5hPct:       burstUsed,
		EffectiveBurst5h: effBurst,
		Burst5hResetAt:   burstReset,
		InFlightCount:    inFlight,
		DaysLeft:         daysLeft,
		ElapsedFrac:      elapsedFrac,
		Pace:             pace,
		Level:            level,
		Label:            label,
		Source:           s.Source,
		FetchedAt:        s.FetchedAt,
		Stale:            s.Stale,
	}
}

func classifyPool(effWeekly, effBurst, daysLeft, pace float64) (string, string) {
	// 1. blocked
	if effWeekly >= HardBlockWeeklyPct || effBurst >= BurstBlockPct {
		if effBurst >= BurstBlockPct {
			return LevelBlocked, "5h burst full"
		}
		return LevelBlocked, "Almost maxed out"
	}
	// 2. expiring (evaluated before reserve/hot for use-it-or-lose-it)
	if daysLeft <= ExpiringWindow.Hours()/24.0 && pace <= 1.0 {
		return LevelExpiring, "Resets soon · use freely"
	}
	// 3. reserve
	if effWeekly >= SmartReservePct && pace > PaceHotThreshold {
		return LevelReserve, "Running hot · saving rest"
	}
	// 4. hot
	if pace > PaceHotThreshold || effBurst >= BurstWarnPct {
		return LevelHot, "Ahead of pace"
	}
	// 5. cool
	return LevelCool, "Plenty of room"
}

// ShouldSkip decides whether a candidate backed by state should be skipped under
// the given quota policy ("spread", "smart", "quality") and critical flag.
// Missing or stale telemetry fails open (returns false, "").
func ShouldSkip(state PoolState, policy string, isCritical bool) (bool, string) {
	if state.Source == "none" || state.Stale {
		return false, ""
	}

	switch state.Level {
	case LevelBlocked:
		if state.EffectiveBurst5h >= BurstBlockPct {
			return true, fmt.Sprintf("its 5h burst window is %.0f%% used (hard cap %.0f%%)", state.EffectiveBurst5h, BurstBlockPct)
		}
		return true, fmt.Sprintf("its quota pool is %.0f%% used (hard cap %.0f%%)", state.EffectiveWeekly, HardBlockWeeklyPct)

	case LevelReserve:
		switch policy {
		case "spread", "smart":
			if !isCritical {
				return true, fmt.Sprintf("its quota pool is %.0f%% used with %.1f days left—saving the rest for Critical tasks", state.EffectiveWeekly, state.DaysLeft)
			}
			return false, ""
		case "quality":
			if state.EffectiveWeekly >= QualityCapPct {
				return true, fmt.Sprintf("its quota pool is %.0f%% used with %.1f days left (above %.0f%% quality cap)", state.EffectiveWeekly, state.DaysLeft, QualityCapPct)
			}
			return false, ""
		}

	case LevelHot:
		if policy == "spread" && !isCritical {
			if state.EffectiveBurst5h >= BurstWarnPct && state.Pace <= PaceHotThreshold {
				return true, fmt.Sprintf("its 5h burst window is %.0f%% used (spreading load)", state.EffectiveBurst5h)
			}
			return true, fmt.Sprintf("its quota pool is %.0f%% used with %.1f days left (pace %.2fx—spreading load)", state.EffectiveWeekly, state.DaysLeft, state.Pace)
		}
		return false, ""

	case LevelExpiring, LevelCool:
		return false, ""
	}

	return false, ""
}

func clamp(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}
