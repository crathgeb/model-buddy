package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/store"
)

func writeClaudeCatalog(t *testing.T, env *testEnv) {
	t.Helper()
	dir := filepath.Join(filepath.Dir(env.claudeSettingsPath), "cache", "model-catalog")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"catalog":{"config":{"models":[{"id":"cc-one","name":"CC One","runtime":{"effort_levels":["low","medium","high"]}}],
		"provider_alias_targets":{"one":{"default":"cc-one"}}},"state":{"model":"cc-one"}}}`
	if err := os.WriteFile(filepath.Join(dir, "acct-cc.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func getJSON(t *testing.T, env *testEnv, method, path string, out any) {
	t.Helper()
	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, httptest.NewRequest(method, "http://127.0.0.1:4317"+path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s = %d: %s", method, path, rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
		t.Fatal(err)
	}
}

func agyView(t *testing.T, env *testEnv) HarnessView {
	t.Helper()
	var resp HarnessesResponse
	getJSON(t, env, http.MethodGet, "/api/harnesses", &resp)
	for _, h := range resp.Harnesses {
		if h.ID == harness.AgyHarnessID {
			return h
		}
	}
	t.Fatal("antigravity missing")
	return HarnessView{}
}

func TestFreshInstallConfigUsesDiscoveredModels(t *testing.T) {
	env := newTestEnv(t)
	writeClaudeCatalog(t, env)

	var resp ConfigResponse
	getJSON(t, env, http.MethodGet, "/api/config", &resp)
	if want := []string{"hard", "everyday", "quick"}; !reflect.DeepEqual(resp.StarterLanes, want) {
		t.Fatalf("starter_lanes = %v, want %v", resp.StarterLanes, want)
	}
	agy := agyView(t, env)
	for _, l := range resp.Config.Lanes {
		if len(l.Fallbacks) != 2 || l.Fallbacks[0].Model != "cc-one" || l.Fallbacks[1].Model != agy.Models[0].ID {
			t.Errorf("lane %q = %+v, want the discovered default of each harness", l.ID, l.Fallbacks)
		}
	}
	if resp.Config.Classifier.LLM.Model != "" {
		t.Errorf("no classifier model may be preselected: %+v", resp.Config.Classifier.LLM)
	}
	if _, err := os.Stat(env.paths.ConfigFile()); !os.IsNotExist(err) {
		t.Errorf("viewing the UI must not write config.yaml")
	}
	// The page load requests config and harnesses together; they share discovery.
	if n := env.discoverCalls.Load(); n != 1 {
		t.Errorf("discovery ran %d times, want 1", n)
	}
}

func TestFreshInstallWithFailedDiscoveryIsEmptyAndRecovers(t *testing.T) {
	env := newTestEnv(t)
	env.discoverErr = errors.New("agy offline")

	var resp ConfigResponse
	getJSON(t, env, http.MethodGet, "/api/config", &resp)
	if len(resp.StarterLanes) != 0 {
		t.Fatalf("starter_lanes = %v, want none", resp.StarterLanes)
	}
	for _, l := range resp.Config.Lanes {
		if l.Fallbacks == nil || len(l.Fallbacks) != 0 {
			t.Errorf("lane %q = %#v, want an empty list", l.ID, l.Fallbacks)
		}
	}
	for i := 0; i < 3; i++ {
		h := agyView(t, env)
		if len(h.Models) != 0 || !strings.Contains(strings.Join(h.Warnings, "\n"), "agy offline") {
			t.Fatalf("want no models and a warning, got %+v", h)
		}
	}
	if n := env.discoverCalls.Load(); n != 1 {
		t.Errorf("failed discovery repeated %d times within the retry delay", n)
	}

	// Refresh bypasses the retry delay, and the lanes can then be filled.
	env.discoverErr = nil
	var view HarnessView
	getJSON(t, env, http.MethodPost, "/api/harnesses/antigravity/refresh", &view)
	if len(view.Models) == 0 {
		t.Fatalf("refresh found no models: %+v", view)
	}
	getJSON(t, env, http.MethodGet, "/api/config", &resp)
	if len(resp.StarterLanes) != 3 {
		t.Fatalf("lanes were not filled after recovery: %v", resp.StarterLanes)
	}
}

func TestOldAndUntrustedCatalogsInUI(t *testing.T) {
	env := newTestEnv(t)
	models := []harness.ModelSpec{{ID: "saved-model", Label: "Saved", PoolID: harness.AgyGeminiPoolID}}

	// Written by an older version: ignored, even though it is recent.
	if err := store.AtomicWriteJSON(env.paths.ModelsFile(harness.AgyHarnessID), map[string]any{
		"harness_id": harness.AgyHarnessID, "fetched_at": env.now, "models": models,
	}, store.FilePerm); err != nil {
		t.Fatal(err)
	}
	if h := agyView(t, env); len(h.Models) != 5 || env.discoverCalls.Load() != 1 {
		t.Fatalf("untrusted catalog was not rediscovered: %+v", h.Models)
	}

	// Trusted but old, and discovery fails: shown as stale with a warning.
	if err := harness.SaveModelCatalog(env.paths, harness.AgyHarnessID, env.now.Add(-3*time.Hour), models, nil); err != nil {
		t.Fatal(err)
	}
	env.discoverErr = errors.New("agy offline")
	h := agyView(t, env)
	if !h.ModelsStale || len(h.Models) != 1 || h.Models[0].ID != "saved-model" || !strings.Contains(strings.Join(h.Warnings, "\n"), "agy offline") {
		t.Fatalf("want saved models marked stale with a warning, got %+v", h)
	}
}

func TestExistingConfigIsPreserved(t *testing.T) {
	env := newTestEnv(t)
	writeClaudeCatalog(t, env)
	cfg := fixtureConfig()
	cfg.Classifier.LLM = config.LLMConfig{Harness: "antigravity", Model: "retired-model", Effort: "low", TimeoutMS: 4000}
	if err := config.Save(env.paths.ConfigFile(), cfg); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(env.paths.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}

	var resp ConfigResponse
	getJSON(t, env, http.MethodGet, "/api/config", &resp)
	agyView(t, env)
	if len(resp.StarterLanes) != 0 || resp.YAML != string(before) {
		t.Errorf("saved config must be returned unchanged (starter_lanes=%v)", resp.StarterLanes)
	}
	if after, _ := os.ReadFile(env.paths.ConfigFile()); string(after) != string(before) {
		t.Errorf("config.yaml was rewritten")
	}
}

func TestVersionReportsNewerInstalledBinary(t *testing.T) {
	e := newUpdEnv(t, "0.1.0", true)
	get := func() VersionResponse {
		t.Helper()
		rec := httptest.NewRecorder()
		e.srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/version", nil))
		var v VersionResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	replace := func(v string) {
		t.Helper()
		tmp := e.exe + ".new"
		if err := os.WriteFile(tmp, append(scriptFor(v), []byte("# "+v+"\n")...), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, e.exe); err != nil {
			t.Fatal(err)
		}
	}

	if v := get(); v.RestartRequired || v.InstalledVersion != "0.1.0" {
		t.Fatalf("unchanged binary: %+v", v)
	}
	replace("0.10.0")
	if v := get(); !v.RestartRequired || v.InstalledVersion != "0.10.0" || v.Version != "0.1.0" {
		t.Fatalf("newer binary: %+v", v)
	}
	replace("0.0.9")
	if v := get(); v.RestartRequired {
		t.Fatalf("an older binary on disk needs no restart: %+v", v)
	}
	if err := os.Remove(e.exe); err != nil {
		t.Fatal(err)
	}
	if v := get(); v.RestartRequired {
		t.Fatalf("missing binary: %+v", v)
	}
}
