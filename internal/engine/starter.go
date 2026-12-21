package engine

import (
	"fmt"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/harness"
)

// Starter effort per built-in lane, used only when the model advertises it.
// Lanes differ by effort, never by model: choosing a stronger or lighter model
// per lane would need a ranking of model names, and that choice is the user's.
const defaultStarterEffort = "medium"

var starterEfforts = map[string]string{
	"hard":  "high",
	"quick": "low",
}

// NeedsStarter reports whether any lane has no models chosen yet.
func NeedsStarter(lanes []config.Lane) bool {
	for _, l := range lanes {
		if len(l.Fallbacks) == 0 {
			return true
		}
	}
	return false
}

// StarterFallbacks builds fallbacks for a lane without any: one per harness in
// order, using the model each harness marks as its own default.
func StarterFallbacks(laneID string, order []string, catalogs map[string]harness.Catalog) []config.Fallback {
	want, ok := starterEfforts[laneID]
	if !ok {
		want = defaultStarterEffort
	}
	out := []config.Fallback{}
	for _, id := range order {
		m, ok := catalogs[id].DefaultModel()
		if !ok {
			continue
		}
		effort := ""
		for _, e := range m.Efforts {
			if e == want {
				effort = e
			}
		}
		out = append(out, config.Fallback{Harness: id, Model: m.ID, Effort: effort})
	}
	return out
}

// FillStarterLanes returns a copy of cfg in which every lane without fallbacks
// has starter fallbacks, plus the IDs of the lanes it filled. Lanes with saved
// fallbacks are never touched. Nothing is written to disk.
func FillStarterLanes(cfg *config.Config, order []string, catalogs map[string]harness.Catalog) (*config.Config, []string) {
	out := cloneConfig(cfg)
	filled := []string{}
	for i := range out.Lanes {
		lane := &out.Lanes[i]
		if len(lane.Fallbacks) > 0 {
			continue
		}
		if fbs := StarterFallbacks(lane.ID, order, catalogs); len(fbs) > 0 {
			lane.Fallbacks = fbs
			filled = append(filled, lane.ID)
		}
	}
	return out, filled
}

// EnabledHarnesses returns the enabled harness IDs in registry order.
func EnabledHarnesses(cfg *config.Config, reg *harness.Registry) []string {
	var out []string
	if reg == nil {
		return out
	}
	for _, id := range reg.IDs() {
		if cfg.HarnessEnabled(id) {
			out = append(out, id)
		}
	}
	return out
}

// StarterWarning explains that a lane is running on starter fallbacks.
func StarterWarning(laneID string) string {
	return fmt.Sprintf("lane %q has no saved models; using each harness's default model (choose models with 'model-buddy ui')", laneID)
}

func emptyLaneError(laneID string, filtered bool) error {
	if filtered {
		return fmt.Errorf("%w: lane %q has no saved models, and no default model is available from the harnesses allowed by --harness/--exclude", ErrNoEligibleFallback, laneID)
	}
	return fmt.Errorf("%w: lane %q has no models: none are saved and none could be discovered (run 'model-buddy status --refresh' to see why, or choose models with 'model-buddy ui')", ErrNoEligibleFallback, laneID)
}
