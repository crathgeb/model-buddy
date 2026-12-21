package engine

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/store"
)

// catalogAdapter is a stub harness with scripted discovery.
type catalogAdapter struct {
	stubAdapter
	models []harness.ModelSpec
	err    error
}

func (c *catalogAdapter) DiscoverModels(context.Context) ([]harness.ModelSpec, []harness.PoolMeta, error) {
	return c.models, nil, c.err
}

func starterEngine(t *testing.T, cfg *config.Config, cc, agy *catalogAdapter) *Engine {
	t.Helper()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	base := t.TempDir()
	paths := store.Paths{ConfigDir: base + "/cfg", StateDir: base + "/state"}
	cc.stubAdapter = stubAdapter{id: harness.ClaudeHarnessID, name: "Claude Code", binary: "claude"}
	agy.stubAdapter = stubAdapter{id: harness.AgyHarnessID, name: "Antigravity", binary: "agy"}
	inflight := store.NewInflightStore(paths)
	inflight.Now = func() time.Time { return now }
	eng := New(cfg, paths, harness.NewRegistry(cc, agy), inflight)
	eng.Now = func() time.Time { return now }
	return eng
}

// Model names here are deliberately meaningless: nothing may depend on them.
func TestFreshInstallPicksFromDiscoveredModels(t *testing.T) {
	cc := &catalogAdapter{models: []harness.ModelSpec{
		{ID: "zeta", Efforts: []string{"low", "medium", "high"}},
		{ID: "alpha", Efforts: []string{"medium", "high"}, Default: true},
	}}
	agy := &catalogAdapter{models: []harness.ModelSpec{
		{ID: "first", EffortsUnknown: true},
		{ID: "second", Efforts: []string{"low"}},
	}}
	eng := starterEngine(t, config.Default(), cc, agy)

	for lane, want := range map[string]string{"hard": "high", "everyday": "medium", "quick": ""} {
		res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: lane})
		if err != nil {
			t.Fatalf("%s: %v", lane, err)
		}
		if res.Harness != harness.ClaudeHarnessID || res.Model != "alpha" || res.Effort != want {
			t.Errorf("%s: picked %s/%s effort %q, want the harness default with effort %q", lane, res.Harness, res.Model, res.Effort, want)
		}
		if len(res.Fallbacks) != 1 || res.Fallbacks[0].Model != "first" || res.Fallbacks[0].Effort != "" {
			t.Errorf("%s: fallbacks = %+v", lane, res.Fallbacks)
		}
		if !strings.Contains(strings.Join(res.Warnings, "\n"), "has no saved models") {
			t.Errorf("%s: missing starter warning: %v", lane, res.Warnings)
		}
	}
	if _, err := os.Stat(eng.Paths.ConfigFile()); !os.IsNotExist(err) {
		t.Errorf("pick must not write a config file")
	}
	for _, l := range eng.Config.Lanes {
		if len(l.Fallbacks) != 0 {
			t.Errorf("pick must not change the loaded config, lane %q = %+v", l.ID, l.Fallbacks)
		}
	}
}

func TestFreshInstallWithoutDiscoveryHasNoModels(t *testing.T) {
	offline := errors.New("offline")
	eng := starterEngine(t, config.Default(), &catalogAdapter{err: offline}, &catalogAdapter{err: offline})
	res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
	if !errors.Is(err, ErrNoEligibleFallback) || res != nil {
		t.Fatalf("got %+v, %v; want ErrNoEligibleFallback", res, err)
	}
	if !strings.Contains(err.Error(), "none could be discovered") {
		t.Errorf("error must explain the empty lane: %v", err)
	}
}

func TestSavedLanesAreNeverFilledOrChanged(t *testing.T) {
	cfg := fixtureConfig()
	cfg.Lanes[1].Fallbacks = nil
	before := cloneConfig(cfg)
	catalogs := map[string]harness.Catalog{
		"claude-code": {Complete: true, Models: []harness.ModelSpec{{ID: "new"}}},
	}
	got, filled := FillStarterLanes(cfg, []string{"claude-code"}, catalogs)
	if !reflect.DeepEqual(filled, []string{"everyday"}) {
		t.Fatalf("filled = %v", filled)
	}
	for _, i := range []int{0, 2} {
		if !reflect.DeepEqual(got.Lanes[i], before.Lanes[i]) {
			t.Errorf("saved lane %q changed", got.Lanes[i].ID)
		}
	}
	if len(cfg.Lanes[1].Fallbacks) != 0 {
		t.Errorf("input config was modified")
	}
}

// A failed discovery must not make a valid saved pick look missing.
func TestObservedOnlyCatalogKeepsSavedPicks(t *testing.T) {
	cfg := fixtureConfig()
	eng := starterEngine(t, cfg, &catalogAdapter{err: errors.New("offline")}, &catalogAdapter{})
	res, err := eng.Pick(context.Background(), PickRequest{ExplicitLane: "hard"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Model != "opus" || len(res.Skipped) != 0 {
		t.Fatalf("saved pick was not honored: %+v", res)
	}
	if !strings.Contains(strings.Join(res.Warnings, "\n"), "claude-code model discovery failed") {
		t.Errorf("missing discovery warning: %v", res.Warnings)
	}
}
