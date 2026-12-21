package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/store"
	"github.com/crathgeb/model-buddy/internal/sysone"
)

const testAgyModelsOut = `gemini-4-neon-high            Gemini Neon (High)
gemini-4-neon-medium          Gemini Neon (Medium)
gemini-4-carbon-medium        Gemini Carbon (Medium)
gemini-4-hydrogen-low         Gemini Hydrogen (Low)
claude-opus-5-5-high          Claude Opus 5.5 (High)
claude-sonnet-5-5-medium      Claude Sonnet 5.5 (Medium)
`

const testAgyUsageJSON = `{
  "status": "SUCCESS",
  "command": {
    "name": "usage",
    "data": {
      "groups": [
        {
          "name": "Gemini Models",
          "description": "Models within this group: Gemini Neon, Gemini Carbon, Gemini Hydrogen",
          "buckets": [
            { "id": "gemini-weekly", "window": "weekly", "remaining_fraction": 0.70, "reset_time": "2026-12-22T08:00:00Z" },
            { "id": "gemini-5h",     "window": "5h",     "remaining_fraction": 0.85, "reset_time": "2026-12-19T01:00:00Z" }
          ]
        },
        {
          "name": "Claude and GPT models",
          "description": "Models within this group: Claude Opus 5.5, Claude Sonnet 5.5",
          "buckets": [
            { "id": "3p-weekly", "window": "weekly", "remaining_fraction": 0.55, "reset_time": "2026-12-22T08:00:00Z" },
            { "id": "3p-5h",     "window": "5h",     "remaining_fraction": 0.90, "reset_time": "2026-12-19T01:00:00Z" }
          ]
        }
      ]
    }
  }
}`

type testEnv struct {
	srv                *Server
	paths              store.Paths
	sysOne             *sysone.Manager
	sysOneHealthy      map[string]bool
	claudeSettingsPath string
	now                time.Time
	discoverCalls      atomic.Int32
	discoverErr        error
	usageCalls         atomic.Int32
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	base := t.TempDir()
	env := &testEnv{
		paths: store.Paths{
			ConfigDir: filepath.Join(base, "cfg"),
			StateDir:  filepath.Join(base, "state"),
		},
		sysOneHealthy:      map[string]bool{},
		claudeSettingsPath: filepath.Join(base, "claude-settings.json"),
		now:                time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC),
	}

	sysOneMgr := sysone.NewManager(env.paths)
	sysOneMgr.Now = func() time.Time { return env.now }
	sysOneMgr.GOOS = "darwin"
	sysOneMgr.HealthTimeout = 100 * time.Millisecond
	sysOneMgr.InstallHealthTimeout = 1 * time.Second
	sysOneMgr.HealthPollInterval = 10 * time.Millisecond
	sysOneMgr.LookPath = func(file string) (string, error) {
		return "/usr/bin/" + file, nil
	}
	sysOneMgr.ExecCmd = func(_ context.Context, _ string, _ []string, _ string, _ ...string) ([]byte, error) {
		return []byte("ok"), nil
	}
	sysOneMgr.StartDaemon = func(dir, scriptPath, logPath string, envVars []string) (sysone.DaemonHandle, error) {
		modelID := filepath.Base(dir)
		env.sysOneHealthy[modelID] = true
		return sysone.DaemonHandle{PID: 99111}, nil
	}
	sysOneMgr.ProcessAlive = func(int) bool { return true }
	sysOneMgr.StopProcess = func(int) error { return nil }
	sysOneMgr.ProbeEndpoint = func(_ context.Context, endpoint string) bool {
		if strings.Contains(endpoint, ":8009") {
			return env.sysOneHealthy[sysone.ModelKev]
		}
		if strings.Contains(endpoint, ":8788") {
			return env.sysOneHealthy[sysone.ModelOpenJev]
		}
		return true
	}
	env.sysOne = sysOneMgr

	regFactory := func(p store.Paths, inflight *store.InflightStore, cfg *config.Config) *harness.Registry {
		cc := harness.NewClaudeCodeAdapter(p, inflight)
		cc.Now = func() time.Time { return env.now }
		cc.ClaudeSettingsPath = env.claudeSettingsPath

		agy := harness.NewAntigravityAdapter(p, inflight)
		agy.Now = func() time.Time { return env.now }
		agy.SpawnRefresh = func(string) error { return nil }
		agy.ExecCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if len(args) > 0 && args[0] == "models" {
				env.discoverCalls.Add(1)
				if env.discoverErr != nil {
					return nil, env.discoverErr
				}
				return []byte(testAgyModelsOut), nil
			}
			env.usageCalls.Add(1)
			return []byte(testAgyUsageJSON), nil
		}

		if cfg != nil {
			cc.ExtraModels = cfg.ExtraModelsFor(harness.ClaudeHarnessID)
			agy.ExtraModels = cfg.ExtraModelsFor(harness.AgyHarnessID)
		}
		return harness.NewRegistry(cc, agy)
	}

	srv, err := NewServer(Options{
		Host:            DefaultHost,
		Port:            DefaultPort,
		ConfigPath:      env.paths.ConfigFile(),
		Paths:           env.paths,
		RegistryFactory: regFactory,
		SysOne:          sysOneMgr,
		Now:             func() time.Time { return env.now },
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	env.srv = srv
	return env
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

func TestBindHostGuard(t *testing.T) {
	if _, err := NewServer(Options{Host: "127.0.0.1", Port: 4317}); err != nil {
		t.Fatalf("expected loopback 127.0.0.1 to succeed, got %v", err)
	}
	if _, err := NewServer(Options{Host: "localhost", Port: 4317}); err != nil {
		t.Fatalf("expected localhost to succeed, got %v", err)
	}
	if _, err := NewServer(Options{Host: "::1", Port: 4317}); err != nil {
		t.Fatalf("expected ::1 to succeed, got %v", err)
	}
	if _, err := NewServer(Options{Host: "0.0.0.0", Port: 4317, AllowNonLoopback: false}); err == nil {
		t.Fatalf("expected non-loopback 0.0.0.0 without AllowNonLoopback to be refused")
	}
	if _, err := NewServer(Options{Host: "192.168.1.10", Port: 4317, AllowNonLoopback: false}); err == nil {
		t.Fatalf("expected non-loopback LAN IP without AllowNonLoopback to be refused")
	}
	if _, err := NewServer(Options{Host: "0.0.0.0", Port: 4317, AllowNonLoopback: true}); err != nil {
		t.Fatalf("expected explicit AllowNonLoopback to permit 0.0.0.0, got %v", err)
	}
	if _, err := NewServer(Options{Host: "127.0.0.1", Port: -1}); err == nil {
		t.Fatalf("expected negative port to fail")
	}
}

func TestGetFavicon(t *testing.T) {
	env := newTestEnv(t)
	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/favicon.svg", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /assets/favicon.svg status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Fatalf("favicon Content-Type = %q, want image/svg+xml", ct)
	}
	var icon struct {
		XMLName xml.Name `xml:"http://www.w3.org/2000/svg svg"`
	}
	if err := xml.Unmarshal(rec.Body.Bytes(), &icon); err != nil {
		t.Fatalf("invalid favicon SVG: %v", err)
	}
}

func TestGetIndexAndEmbeddedAssets(t *testing.T) {
	env := newTestEnv(t)

	// GET /
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/", nil)
	env.srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("GET / Content-Type = %q, want text/html", ct)
	}
	body := rec.Body.String()
	for _, needle := range []string{
		`data-theme="light"`,
		"model-buddy",
		"/assets/app.css",
		"/assets/app.js",
		"/assets/favicon.svg",
		"appSidebar",
		"mobileMenuBtn",
		"Harnesses",
		"Routing Lanes",
		"Quota Policy",
		"Classification",
		"Try It Out",
		"Audit Log",
		"termShell",
		"auditWorkspace",
		"auditInspector",
		"saveBar",
	} {
		if !strings.Contains(body, needle) {
			t.Errorf("GET / body missing expected Quiet Utility marker %q", needle)
		}
	}
	for _, removed := range []string{"Step 01 of 06", `data-mode="dark"`, "Decision Making"} {
		if strings.Contains(body, removed) {
			t.Errorf("GET / body should not include removed Atelier Press wizard marker %q", removed)
		}
	}

	// GET /assets/app.css
	recCSS := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(recCSS, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/assets/app.css", nil))
	if recCSS.Code != http.StatusOK {
		t.Fatalf("GET /assets/app.css status = %d, want 200", recCSS.Code)
	}
	cssBody := recCSS.Body.String()
	for _, token := range []string{
		`[data-theme="light"]`,
		`[data-theme="dark"]`,
		"#eae7e0",
		"#f4f2ec",
		"#2f5bc7",
		"#181a1e",
		"#1f2228",
		"#6c93ff",
		".harness-bottom",
		".audit-workspace",
		".terminal-shell",
	} {
		if !strings.Contains(cssBody, token) {
			t.Errorf("app.css missing Quiet Utility design token/selector %q", token)
		}
	}
	if strings.Contains(cssBody, `[data-mode="dark"]`) || strings.Contains(cssBody, "#f25c2a") {
		t.Errorf("app.css should not contain superseded Atelier Press tokens")
	}
	if !strings.Contains(cssBody, ".btn.sidebar-close-btn {\n  display: none;\n  margin-left: auto;\n}") {
		t.Errorf("app.css must hide .btn.sidebar-close-btn by default on desktop to beat .btn specificity")
	}
	if !strings.Contains(cssBody, "  .btn.sidebar-close-btn {\n    display: inline-flex;\n  }") {
		t.Errorf("app.css must show .btn.sidebar-close-btn inside the mobile media query")
	}

	// GET /assets/app.js
	recJS := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(recJS, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/assets/app.js", nil))
	if recJS.Code != http.StatusOK {
		t.Fatalf("GET /assets/app.js status = %d, want 200", recJS.Code)
	}
	jsBody := recJS.Body.String()
	for _, apiMarker := range []string{"/api/config", "/api/harnesses", "/api/quota", "/api/simulate", "/api/audit", "/api/system-one", "laneDescField"} {
		if !strings.Contains(jsBody, apiMarker) {
			t.Errorf("app.js missing expected wiring marker %q", apiMarker)
		}
	}

	// Unknown route -> 404
	rec404 := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/does-not-exist", nil))
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("GET /does-not-exist status = %d, want 404", rec404.Code)
	}
}

func TestConfigGetAndPut(t *testing.T) {
	env := newTestEnv(t)

	// 1. GET /api/config returns default config when file does not exist yet.
	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/config status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var getResp ConfigResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("decode GET /api/config: %v", err)
	}
	if getResp.Config == nil || getResp.Config.QuotaPolicy != "smart" {
		t.Fatalf("unexpected default config: %+v", getResp.Config)
	}
	if getResp.ConfigPath != env.paths.ConfigFile() {
		t.Fatalf("config_path = %q, want %q", getResp.ConfigPath, env.paths.ConfigFile())
	}
	if !strings.Contains(getResp.YAML, "quota_policy: smart") {
		t.Fatalf("expected yaml preview to contain quota_policy: smart, got:\n%s", getResp.YAML)
	}

	// 2. PUT /api/config valid update persists atomically.
	updated := getResp.Config
	updated.QuotaPolicy = "spread"
	updated.Lanes = append(updated.Lanes, config.Lane{
		ID:          "frontend",
		Name:        "Frontend UI",
		Description: "  Frontend styling work.  ",
		ReserveTTL:  "6m",
		Tags:        []string{"CSS", "React", "css"},
		Fallbacks: []config.Fallback{
			{Harness: "claude-code", Model: "sonnet", Effort: "medium"},
		},
	})
	payload, _ := json.Marshal(updated)

	putReq := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:4317/api/config", bytes.NewReader(payload))
	putReq.Header.Set("Content-Type", "application/json")
	putReq.Header.Set("Origin", "http://127.0.0.1:4317")
	putRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(putRec, putReq)

	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/config status = %d, want 200: %s", putRec.Code, putRec.Body.String())
	}
	var saveResp SaveConfigResponse
	if err := json.Unmarshal(putRec.Body.Bytes(), &saveResp); err != nil {
		t.Fatalf("decode PUT /api/config: %v", err)
	}
	if !saveResp.OK || saveResp.Config.QuotaPolicy != "spread" {
		t.Fatalf("unexpected save response: %+v", saveResp)
	}
	if !strings.Contains(saveResp.YAML, "quota_policy: spread") {
		t.Fatalf("expected saved yaml to contain spread policy")
	}

	// Verify persisted on disk and normalized tags.
	onDisk, err := config.Load(env.paths.ConfigFile())
	if err != nil {
		t.Fatalf("config.Load after PUT: %v", err)
	}
	if onDisk.QuotaPolicy != "spread" {
		t.Fatalf("persisted quota_policy = %q, want spread", onDisk.QuotaPolicy)
	}
	feLane, ok := onDisk.FindLane("frontend")
	if !ok || len(feLane.Tags) != 2 || feLane.Tags[0] != "css" || feLane.Tags[1] != "react" {
		t.Fatalf("expected normalized deduplicated frontend tags, got %+v", feLane)
	}
	if feLane.Description != "Frontend styling work." {
		t.Fatalf("persisted description = %q", feLane.Description)
	}

	// 3. PUT /api/config invalid JSON -> 400.
	badJSONReq := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:4317/api/config", strings.NewReader(`{not-json`))
	badJSONRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(badJSONRec, badJSONReq)
	if badJSONRec.Code != http.StatusBadRequest {
		t.Fatalf("PUT invalid JSON status = %d, want 400", badJSONRec.Code)
	}
	var errResp map[string]string
	if err := json.Unmarshal(badJSONRec.Body.Bytes(), &errResp); err != nil || errResp["error"] == "" {
		t.Fatalf("expected JSON error body on 400, got %s", badJSONRec.Body.String())
	}

	// 4. PUT /api/config validation failure -> 400 and disk remains untouched.
	invalidCfg := config.Default()
	invalidCfg.QuotaPolicy = "invalid-policy"
	invalidPayload, _ := json.Marshal(invalidCfg)
	badValReq := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:4317/api/config", bytes.NewReader(invalidPayload))
	badValRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(badValRec, badValReq)
	if badValRec.Code != http.StatusBadRequest {
		t.Fatalf("PUT invalid config status = %d, want 400: %s", badValRec.Code, badValRec.Body.String())
	}
	stillOnDisk, _ := config.Load(env.paths.ConfigFile())
	if stillOnDisk.QuotaPolicy != "spread" {
		t.Fatalf("invalid PUT overwrote saved config; got %q", stillOnDisk.QuotaPolicy)
	}
}

func TestHarnessesGetAndDriftWarnings(t *testing.T) {
	env := newTestEnv(t)
	writeClaudeCatalog(t, env)

	// Save a config referencing a drifted antigravity model ("gemini-4-deprecated").
	cfg := fixtureConfig()
	cfg.Lanes[0].Fallbacks[1].Model = "gemini-4-deprecated"
	if err := config.Save(env.paths.ConfigFile(), cfg); err != nil {
		t.Fatalf("config.Save: %v", err)
	}

	// Pre-seed Claude usage cache & Antigravity catalog cache.
	reset := env.now.Add(84 * time.Hour)
	if err := harness.SaveUsageCache(env.paths, harness.UsageCache{
		HarnessID: harness.ClaudeHarnessID,
		FetchedAt: env.now.Add(-5 * time.Minute),
		Pools: []harness.PoolSnapshot{{
			HarnessID:     harness.ClaudeHarnessID,
			PoolID:        harness.ClaudePoolID,
			PoolLabel:     harness.ClaudePoolLabel,
			WeeklyUsedPct: 42,
			WeeklyResetAt: &reset,
			Burst5hPct:    15,
			FetchedAt:     env.now.Add(-5 * time.Minute),
			Source:        harness.ClaudeSourceShim,
		}},
	}); err != nil {
		t.Fatalf("SaveUsageCache claude: %v", err)
	}
	if err := harness.SaveModelCatalog(env.paths, harness.AgyHarnessID, env.now.Add(-2*time.Minute), []harness.ModelSpec{
		{ID: "gemini-4-neon", Label: "Gemini Neon", PoolID: harness.AgyGeminiPoolID, Efforts: []string{"high"}},
		{ID: "gemini-4-carbon", Label: "Gemini Carbon", PoolID: harness.AgyGeminiPoolID, Efforts: []string{"medium"}},
		{ID: "gemini-4-hydrogen", Label: "Gemini Hydrogen", PoolID: harness.AgyGeminiPoolID, Efforts: []string{"low"}},
		{ID: "claude-opus-5-5", Label: "Claude Opus 5.5", PoolID: harness.AgyClaudePoolID, Efforts: []string{"high"}},
		{ID: "claude-sonnet-5-5", Label: "Claude Sonnet 5.5", PoolID: harness.AgyClaudePoolID, Efforts: []string{"medium"}},
	}, nil); err != nil {
		t.Fatalf("SaveModelCatalog agy: %v", err)
	}

	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/harnesses", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/harnesses status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var resp HarnessesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode GET /api/harnesses: %v", err)
	}
	if len(resp.Harnesses) != 2 {
		t.Fatalf("got %d harnesses, want 2", len(resp.Harnesses))
	}

	var agyView *HarnessView
	for i := range resp.Harnesses {
		h := &resp.Harnesses[i]
		if h.Name == "" || h.SourceLabel == "" || h.DiscoveryCmd == "" {
			t.Errorf("harness %q missing metadata: %+v", h.ID, h)
		}
		if len(h.Models) == 0 {
			t.Errorf("harness %q expected discovered models", h.ID)
		}
		if len(h.Pools) == 0 {
			t.Errorf("harness %q expected evaluated pools", h.ID)
		}
		if h.ID == harness.AgyHarnessID {
			agyView = h
		}
	}

	if agyView == nil {
		t.Fatalf("antigravity harness missing from response")
	}
	foundDrift := false
	for _, w := range agyView.Warnings {
		if strings.Contains(w, "gemini-4-deprecated") {
			foundDrift = true
			break
		}
	}
	if !foundDrift {
		t.Fatalf("expected live-catalog drift warning for gemini-4-deprecated, got warnings: %v", agyView.Warnings)
	}
}

func TestHarnessRefreshValidAndNotFound(t *testing.T) {
	env := newTestEnv(t)

	// Pre-seed fresh usage and model cache so SWR would not refresh.
	reset := env.now.Add(84 * time.Hour)
	_ = harness.SaveUsageCache(env.paths, harness.UsageCache{
		HarnessID: harness.AgyHarnessID,
		FetchedAt: env.now.Add(-10 * time.Second),
		Pools: []harness.PoolSnapshot{{
			HarnessID:     harness.AgyHarnessID,
			PoolID:        harness.AgyGeminiPoolID,
			PoolLabel:     "Gemini Models Pool",
			WeeklyUsedPct: 99,
			WeeklyResetAt: &reset,
			FetchedAt:     env.now.Add(-10 * time.Second),
			Source:        harness.AgyUsageSource,
		}},
	})
	_ = harness.SaveModelCatalog(env.paths, harness.AgyHarnessID, env.now.Add(-10*time.Second), []harness.ModelSpec{
		{ID: "stale-model", Label: "Stale Model", PoolID: harness.AgyGeminiPoolID},
	}, nil)

	// POST /api/harnesses/antigravity/refresh forces live DiscoverModels() + FetchQuota().
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/harnesses/antigravity/refresh", nil)
	req.Header.Set("Origin", "http://localhost:4317")
	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST refresh status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if env.discoverCalls.Load() != 1 || env.usageCalls.Load() != 1 {
		t.Fatalf("expected 1 live discover & 1 live usage call, got discover=%d usage=%d", env.discoverCalls.Load(), env.usageCalls.Load())
	}

	var view HarnessView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode refresh response: %v", err)
	}
	if view.ID != harness.AgyHarnessID || len(view.Models) != 5 || len(view.Pools) != 2 {
		t.Fatalf("unexpected refreshed view: id=%q models=%d pools=%d", view.ID, len(view.Models), len(view.Pools))
	}
	if view.LastSynced == "" {
		t.Errorf("expected non-empty last_synced after refresh")
	}

	// Unknown harness -> 404.
	notFoundRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(notFoundRec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/harnesses/unknown-xyz/refresh", nil))
	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("POST unknown harness refresh status = %d, want 404", notFoundRec.Code)
	}
	var errResp map[string]string
	if err := json.Unmarshal(notFoundRec.Body.Bytes(), &errResp); err != nil || errResp["error"] == "" {
		t.Fatalf("expected JSON error body on 404, got %s", notFoundRec.Body.String())
	}
}

func TestQuotaEndpoint(t *testing.T) {
	env := newTestEnv(t)

	// Seed Claude usage cache and add 1 active in-flight reservation after fetched_at.
	reset := env.now.Add(84 * time.Hour)
	_ = harness.SaveUsageCache(env.paths, harness.UsageCache{
		HarnessID: harness.ClaudeHarnessID,
		FetchedAt: env.now.Add(-2 * time.Minute),
		Pools: []harness.PoolSnapshot{{
			HarnessID:     harness.ClaudeHarnessID,
			PoolID:        harness.ClaudePoolID,
			PoolLabel:     harness.ClaudePoolLabel,
			WeeklyUsedPct: 40,
			WeeklyResetAt: &reset,
			Burst5hPct:    10,
			FetchedAt:     env.now.Add(-2 * time.Minute),
			Source:        harness.ClaudeSourceShim,
		}},
	})

	inflight := store.NewInflightStore(env.paths)
	inflight.Now = func() time.Time { return env.now }
	if _, err := inflight.Add(harness.ClaudeHarnessID, harness.ClaudePoolID, 10*time.Minute); err != nil {
		t.Fatalf("inflight.Add: %v", err)
	}

	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/quota", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/quota status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var resp QuotaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode GET /api/quota: %v", err)
	}
	if resp.InflightCount != 1 {
		t.Fatalf("inflight_count = %d, want 1", resp.InflightCount)
	}
	if len(resp.Pools) < 2 {
		t.Fatalf("expected pools across harnesses, got %d", len(resp.Pools))
	}

	foundClaude := false
	for _, p := range resp.Pools {
		if p.PoolID == harness.ClaudePoolID {
			foundClaude = true
			if p.InFlightCount != 1 || p.EffectiveWeekly != 41.5 {
				t.Fatalf("expected claude pool inflight=1 effective=41.5, got inflight=%d eff=%.1f", p.InFlightCount, p.EffectiveWeekly)
			}
		}
	}
	if !foundClaude {
		t.Fatalf("claude-main pool not found in GET /api/quota response")
	}
}

func TestSimulateEndpointZeroInflightSideEffects(t *testing.T) {
	env := newTestEnv(t)
	if err := config.Save(env.paths.ConfigFile(), fixtureConfig()); err != nil {
		t.Fatalf("config.Save: %v", err)
	}

	// Confirm inflight.json does not exist before simulation.
	if _, err := os.Stat(env.paths.InflightFile()); !os.IsNotExist(err) {
		t.Fatalf("expected inflight.json to not exist initially")
	}

	simBody := `{
		"prompt": "Debug race condition in OAuth token refresh and redesign architecture",
		"critical": false,
		"policy": "smart",
		"classifier": "deterministic",
		"enabled": {"claude-code": true, "antigravity": true},
		"pools": {
			"claude-main": {"used": 80, "days_left": 3.5, "burst_5h": 30},
			"agy-gemini":  {"used": 30, "days_left": 3.5, "burst_5h": 20},
			"agy-claude":  {"used": 45, "days_left": 3.5, "burst_5h": 15}
		}
	}`

	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/simulate", strings.NewReader(simBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://127.0.0.1:4317")
	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/simulate status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var resp SimulateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode POST /api/simulate: %v", err)
	}
	if resp.PickResult == nil {
		t.Fatalf("expected non-nil PickResult")
	}
	if resp.Lane != "hard" || resp.Harness != harness.AgyHarnessID || resp.Model != "gemini-4-neon" {
		t.Fatalf("expected hard -> antigravity/gemini-4-neon under hot claude, got lane=%q harness=%q model=%q", resp.Lane, resp.Harness, resp.Model)
	}
	if len(resp.Skipped) != 1 || resp.Skipped[0].Harness != harness.ClaudeHarnessID {
		t.Fatalf("expected claude-code in skipped[0], got %+v", resp.Skipped)
	}
	if resp.Reserved || resp.ReservationID != "" {
		t.Fatalf("simulate must never reserve: reserved=%v id=%q", resp.Reserved, resp.ReservationID)
	}
	if !strings.Contains(resp.YAML, "quota_policy: smart") {
		t.Fatalf("expected yaml preview in simulate response, got:\n%s", resp.YAML)
	}

	// Verify zero writes to inflight.json.
	if _, err := os.Stat(env.paths.InflightFile()); !os.IsNotExist(err) {
		t.Fatalf("POST /api/simulate must NEVER create inflight.json")
	}

	// Critical override should select rank #1 (claude-code opus).
	critBody := strings.Replace(simBody, `"critical": false`, `"critical": true`, 1)
	critRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(critRec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/simulate", strings.NewReader(critBody)))
	if critRec.Code != http.StatusOK {
		t.Fatalf("POST /api/simulate critical status = %d, want 200", critRec.Code)
	}
	var critResp SimulateResponse
	_ = json.Unmarshal(critRec.Body.Bytes(), &critResp)
	if critResp.Harness != harness.ClaudeHarnessID || critResp.Model != "opus" {
		t.Fatalf("expected critical override to pick claude-code/opus, got %s/%s", critResp.Harness, critResp.Model)
	}

	// All harnesses disabled returns structured no_eligible_fallback with YAML preview.
	noneBody := strings.Replace(simBody, `{"claude-code": true, "antigravity": true}`, `{"claude-code": false, "antigravity": false}`, 1)
	noneRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(noneRec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/simulate", strings.NewReader(noneBody)))
	if noneRec.Code != http.StatusOK {
		t.Fatalf("POST /api/simulate disabled status = %d, want 200: %s", noneRec.Code, noneRec.Body.String())
	}
	var noneResp SimulateResponse
	_ = json.Unmarshal(noneRec.Body.Bytes(), &noneResp)
	if noneResp.Error != "no_eligible_fallback" || noneResp.YAML == "" {
		t.Fatalf("expected no_eligible_fallback error and yaml preview, got %+v", noneResp)
	}

	// Invalid policy returns 400.
	badRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(badRec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/simulate", strings.NewReader(`{"policy":"nope"}`)))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/simulate invalid policy status = %d, want 400", badRec.Code)
	}

	// Final double-check: inflight.json and audit.jsonl still do not exist.
	if _, err := os.Stat(env.paths.InflightFile()); !os.IsNotExist(err) {
		t.Fatalf("inflight.json was unexpectedly created during simulation tests")
	}
	if _, err := os.Stat(env.paths.AuditFile()); !os.IsNotExist(err) {
		t.Fatalf("audit.jsonl was unexpectedly created during simulation tests")
	}
}

func TestOriginCSRFGuard(t *testing.T) {
	env := newTestEnv(t)

	badOrigins := []string{
		"http://evil.example",
		"https://evil.example",
		"http://evil.example:4317",
		"http://127.0.0.1:9999",
		"http://localhost:9999",
		"https://127.0.0.1:4317",
		"https://localhost:4317",
		"http://127.0.0.1:4317/extra",
		"null",
	}

	mutating := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPut, "/api/config", `{}`},
		{http.MethodPost, "/api/simulate", `{}`},
		{http.MethodPost, "/api/harnesses/antigravity/refresh", ``},
		{http.MethodPost, "/api/harnesses/claude-code/setup", ``},
		{http.MethodDelete, "/api/harnesses/claude-code/setup", ``},
		{http.MethodPost, "/api/system-one/kev/install", `{}`},
		{http.MethodPost, "/api/system-one/kev/start", `{}`},
		{http.MethodDelete, "/api/system-one/kev", ``},
		{http.MethodDelete, "/api/audit", ``},
		{http.MethodDelete, "/api/config", ``},
	}

	for _, ep := range mutating {
		for _, origin := range badOrigins {
			req := httptest.NewRequest(ep.method, "http://127.0.0.1:4317"+ep.path, strings.NewReader(ep.body))
			req.Header.Set("Origin", origin)
			rec := httptest.NewRecorder()
			env.srv.Handler().ServeHTTP(rec, req)

			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s with Origin %q: status = %d, want 403", ep.method, ep.path, origin, rec.Code)
				continue
			}
			var errResp map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil || errResp["error"] == "" {
				t.Errorf("%s %s with Origin %q: expected JSON error body, got %q", ep.method, ep.path, origin, rec.Body.String())
			}
		}
	}

	// Allowed loopback origins matching port 4317 must not be rejected with 403.
	allowedOrigins := []string{
		"",
		"http://127.0.0.1:4317",
		"http://localhost:4317",
		"http://[::1]:4317",
	}
	for _, origin := range allowedOrigins {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/simulate", strings.NewReader(`{"prompt":"debug"}`))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		env.srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("POST /api/simulate with allowed Origin %q: status = %d, want 200: %s", origin, rec.Code, rec.Body.String())
		}
	}

	// GET requests with an Origin header are not blocked by mutating CSRF guard.
	getReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/config", nil)
	getReq.Header.Set("Origin", "http://evil.example")
	getRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Errorf("GET /api/config should not be blocked by mutating CSRF guard, got %d", getRec.Code)
	}
}

func TestSystemOneEndpointsLifecycleAndErrors(t *testing.T) {
	env := newTestEnv(t)

	// 1. GET /api/system-one returns all 3 catalog models (kev first, openjev, jev-api) initially uninstalled.
	getReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/system-one", nil)
	getRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/system-one status = %d, want 200: %s", getRec.Code, getRec.Body.String())
	}
	var initial sysone.StatusSnapshot
	if err := json.Unmarshal(getRec.Body.Bytes(), &initial); err != nil {
		t.Fatalf("decode GET /api/system-one: %v", err)
	}
	if initial.Active != "" || len(initial.Models) != 3 {
		t.Fatalf("unexpected initial system-one status: active=%q len=%d", initial.Active, len(initial.Models))
	}
	if initial.Models[0].ID != sysone.ModelKev || initial.Models[0].Badge != "Recommended" ||
		initial.Models[1].ID != sysone.ModelOpenJev || initial.Models[2].ID != sysone.ModelJevAPI {
		t.Fatalf("unexpected catalog order/metadata: %+v", initial.Models)
	}
	for _, m := range initial.Models {
		if m.Installed || m.Active || m.Healthy {
			t.Errorf("expected initial model %q uninstalled/inactive/unhealthy, got %+v", m.ID, m)
		}
	}

	// 2. Unknown or removed model ID (including laya-onnx) -> 404 on install, start, and delete.
	for _, badID := range []string{"no-such-model", "laya-onnx"} {
		unkInstall := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/system-one/"+badID+"/install", strings.NewReader(`{}`))
		unkInstallRec := httptest.NewRecorder()
		env.srv.Handler().ServeHTTP(unkInstallRec, unkInstall)
		if unkInstallRec.Code != http.StatusNotFound {
			t.Fatalf("POST unknown install %q status = %d, want 404", badID, unkInstallRec.Code)
		}

		unkStart := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/system-one/"+badID+"/start", strings.NewReader(`{}`))
		unkStartRec := httptest.NewRecorder()
		env.srv.Handler().ServeHTTP(unkStartRec, unkStart)
		if unkStartRec.Code != http.StatusNotFound {
			t.Fatalf("POST unknown start %q status = %d, want 404", badID, unkStartRec.Code)
		}

		unkDel := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:4317/api/system-one/"+badID, nil)
		unkDelRec := httptest.NewRecorder()
		env.srv.Handler().ServeHTTP(unkDelRec, unkDel)
		if unkDelRec.Code != http.StatusNotFound {
			t.Fatalf("DELETE unknown %q status = %d, want 404", badID, unkDelRec.Code)
		}
	}

	// 3. Invalid JSON or invalid endpoint/api_key_env -> 400.
	badBodyReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/system-one/jev-api/install", strings.NewReader(`{invalid`))
	badBodyRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(badBodyRec, badBodyReq)
	if badBodyRec.Code != http.StatusBadRequest {
		t.Fatalf("POST invalid JSON status = %d, want 400", badBodyRec.Code)
	}

	badEnvReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/system-one/jev-api/install", strings.NewReader(`{"api_key_env":"INVALID-KEY!"}`))
	badEnvRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(badEnvRec, badEnvReq)
	if badEnvRec.Code != http.StatusBadRequest {
		t.Fatalf("POST invalid api_key_env status = %d, want 400", badEnvRec.Code)
	}

	// 4. POST /api/system-one/kev/install (empty body allowed) installs, starts daemon, bumps legacy timeout_ms < 6000 to 6000, and atomically updates config.yaml.
	legacyCfg := config.Default()
	legacyCfg.Classifier.SystemOne.TimeoutMS = 2500
	if err := config.Save(env.paths.ConfigFile(), legacyCfg); err != nil {
		t.Fatalf("seed legacy config: %v", err)
	}
	instReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/system-one/kev/install", nil)
	instReq.Header.Set("Origin", "http://127.0.0.1:4317")
	instRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(instRec, instReq)
	if instRec.Code != http.StatusOK {
		t.Fatalf("POST install kev status = %d, want 200: %s", instRec.Code, instRec.Body.String())
	}
	var afterKev sysone.StatusSnapshot
	if err := json.Unmarshal(instRec.Body.Bytes(), &afterKev); err != nil {
		t.Fatalf("decode install kev: %v", err)
	}
	if afterKev.Active != sysone.ModelKev {
		t.Fatalf("afterKev.Active = %q, want kev", afterKev.Active)
	}
	var foundKev sysone.ModelStatus
	for _, m := range afterKev.Models {
		if m.ID == sysone.ModelKev {
			foundKev = m
		}
	}
	if !foundKev.Installed || !foundKev.Active || !foundKev.Healthy {
		t.Fatalf("expected kev installed/active/healthy, got %+v", foundKev)
	}
	cfgOnDisk, err := config.Load(env.paths.ConfigFile())
	if err != nil {
		t.Fatalf("load config after install: %v", err)
	}
	if cfgOnDisk.Classifier.SystemOne.ActiveModel != sysone.ModelKev || cfgOnDisk.Classifier.SystemOne.Endpoint != "http://127.0.0.1:8009/v1/systemone" {
		t.Fatalf("config.yaml not updated after kev install: %+v", cfgOnDisk.Classifier.SystemOne)
	}
	if cfgOnDisk.Classifier.SystemOne.TimeoutMS != config.DefaultSystemOneTimeoutMS {
		t.Fatalf("expected legacy timeout_ms 500 to be bumped to %d on kev install, got %d", config.DefaultSystemOneTimeoutMS, cfgOnDisk.Classifier.SystemOne.TimeoutMS)
	}

	// 4b. Simulate stopped daemon -> GET /api/system-one reports healthy=false, POST /start restarts it.
	env.sysOneHealthy[sysone.ModelKev] = false
	stoppedRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(stoppedRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/system-one", nil))
	var stoppedSnap sysone.StatusSnapshot
	_ = json.Unmarshal(stoppedRec.Body.Bytes(), &stoppedSnap)
	for _, m := range stoppedSnap.Models {
		if m.ID == sysone.ModelKev && (!m.Installed || m.Healthy) {
			t.Fatalf("expected stopped kev installed=true healthy=false, got %+v", m)
		}
	}

	startReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/system-one/kev/start", strings.NewReader(`{"activate":true}`))
	startReq.Header.Set("Origin", "http://127.0.0.1:4317")
	startRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusOK {
		t.Fatalf("POST start kev status = %d, want 200: %s", startRec.Code, startRec.Body.String())
	}
	var startedSnap sysone.StatusSnapshot
	_ = json.Unmarshal(startRec.Body.Bytes(), &startedSnap)
	for _, m := range startedSnap.Models {
		if m.ID == sysone.ModelKev && !m.Healthy {
			t.Fatalf("expected kev healthy after start, got %+v", m)
		}
	}

	// 4c. Failed install (e.g. openjev on macOS) returns error JSON and does NOT mark installed.
	ojReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/system-one/openjev/install", nil)
	ojReq.Header.Set("Origin", "http://127.0.0.1:4317")
	ojRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(ojRec, ojReq)
	if ojRec.Code == http.StatusOK {
		t.Fatalf("expected openjev macOS install to fail, got 200: %s", ojRec.Body.String())
	}
	if !strings.Contains(ojRec.Body.String(), "CUDA") {
		t.Fatalf("expected actionable CUDA error in JSON body, got: %s", ojRec.Body.String())
	}
	if env.sysOne.IsInstalled(sysone.ModelOpenJev) {
		t.Fatal("failed openjev install must not mark model installed")
	}

	// 5. POST /api/system-one/jev-api/install with custom api_key_env & endpoint (hosted model does not bump timeout_ms 500).
	seedHostedCfg, err := config.Load(env.paths.ConfigFile())
	if err != nil {
		t.Fatalf("load config before jev-api install: %v", err)
	}
	seedHostedCfg.Classifier.SystemOne.TimeoutMS = 500
	if err := config.Save(env.paths.ConfigFile(), seedHostedCfg); err != nil {
		t.Fatalf("save config before jev-api install: %v", err)
	}
	t.Setenv("MY_TYPESAFE_TEST_KEY", "sk-test-token")
	jevReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/system-one/jev-api/install", strings.NewReader(`{"api_key_env":"MY_TYPESAFE_TEST_KEY","endpoint":"https://api.typesafe.ai/v1/systemone"}`))
	jevReq.Header.Set("Origin", "http://localhost:4317")
	jevRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(jevRec, jevReq)
	if jevRec.Code != http.StatusOK {
		t.Fatalf("POST install jev-api status = %d, want 200: %s", jevRec.Code, jevRec.Body.String())
	}
	cfgAfterJev, err := config.Load(env.paths.ConfigFile())
	if err != nil {
		t.Fatalf("load config after jev-api install: %v", err)
	}
	if cfgAfterJev.Classifier.SystemOne.TimeoutMS != 500 {
		t.Fatalf("hosted jev-api install should not bump timeout_ms 500, got %d", cfgAfterJev.Classifier.SystemOne.TimeoutMS)
	}
	var afterJev sysone.StatusSnapshot
	if err := json.Unmarshal(jevRec.Body.Bytes(), &afterJev); err != nil {
		t.Fatalf("decode install jev-api: %v", err)
	}
	if afterJev.Active != sysone.ModelJevAPI {
		t.Fatalf("afterJev.Active = %q, want jev-api", afterJev.Active)
	}
	var foundJev sysone.ModelStatus
	for _, m := range afterJev.Models {
		if m.ID == sysone.ModelJevAPI {
			foundJev = m
		}
	}
	if !foundJev.Installed || !foundJev.Active || !foundJev.Healthy {
		t.Fatalf("expected jev-api installed/active/healthy, got %+v", foundJev)
	}

	// 6. DELETE /api/system-one/jev-api removes files and clears active model in config.yaml.
	delReq := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:4317/api/system-one/jev-api", nil)
	delReq.Header.Set("Origin", "http://127.0.0.1:4317")
	delRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE jev-api status = %d, want 200: %s", delRec.Code, delRec.Body.String())
	}
	var afterDel sysone.StatusSnapshot
	if err := json.Unmarshal(delRec.Body.Bytes(), &afterDel); err != nil {
		t.Fatalf("decode delete jev-api: %v", err)
	}
	if afterDel.Active != "" {
		t.Fatalf("expected active cleared after deleting active model, got %q", afterDel.Active)
	}
	cfgAfterDel, err := config.Load(env.paths.ConfigFile())
	if err != nil {
		t.Fatalf("load config after delete: %v", err)
	}
	if cfgAfterDel.Classifier.SystemOne.ActiveModel != "" {
		t.Fatalf("expected config active_model cleared, got %q", cfgAfterDel.Classifier.SystemOne.ActiveModel)
	}
	if _, statErr := os.Stat(env.paths.SystemOneDir(sysone.ModelJevAPI)); !os.IsNotExist(statErr) {
		t.Fatalf("expected jev-api dir removed, stat err=%v", statErr)
	}
}

func TestSimulateWithSystemOneClassifierAndDegradation(t *testing.T) {
	env := newTestEnv(t)

	mockSysOne := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"kev","answers":{"lane":{"type":"choice","choice":"hard","confidence":0.92,"answer_confidence":0.92}}}`))
	}))
	defer mockSysOne.Close()

	// Happy path via POST /api/simulate with system_one mode.
	body := map[string]any{
		"prompt":     "Untangle opaque legacy module",
		"classifier": "system_one",
		"system_one": map[string]any{
			"active_model": "kev",
			"endpoint":     mockSysOne.URL + "/v1/systemone",
			"timeout_ms":   500,
		},
	}
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/simulate", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/simulate system_one status = %d: %s", rec.Code, rec.Body.String())
	}
	var simResp SimulateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &simResp); err != nil {
		t.Fatalf("decode simulate response: %v", err)
	}
	if simResp.Classifier != "system_one" || simResp.Lane != "hard" || simResp.ClassifierFallbackReason != "" {
		t.Fatalf("unexpected system_one simulate result: %+v", simResp.PickResult)
	}

	// Unreachable system_one degrades cleanly to deterministic Fast Rules.
	mockSysOne.Close()
	req2 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/simulate", bytes.NewReader(raw))
	rec2 := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("POST /api/simulate degraded status = %d: %s", rec2.Code, rec2.Body.String())
	}
	var degraded SimulateResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &degraded); err != nil {
		t.Fatalf("decode degraded simulate response: %v", err)
	}
	if degraded.Classifier != "deterministic" || degraded.ClassifierFallbackReason == "" {
		t.Fatalf("expected deterministic fallback with reason, got %+v", degraded.PickResult)
	}
}

func TestHarnessSetupEndpointsLifecycleAndErrors(t *testing.T) {
	env := newTestEnv(t)

	// Seed an isolated temp Claude settings.json with an existing upstream statusLine.
	origSettings := map[string]any{
		"theme": "dark",
		"statusLine": map[string]any{
			"type":    "command",
			"command": "/usr/local/bin/my-statusline",
		},
	}
	if err := store.AtomicWriteJSON(env.claudeSettingsPath, origSettings, 0600); err != nil {
		t.Fatalf("seed temp settings.json: %v", err)
	}

	// 1. GET /api/harnesses reports setup metadata without mutating settings.json.
	getRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/harnesses", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/harnesses status = %d, want 200: %s", getRec.Code, getRec.Body.String())
	}
	var hResp HarnessesResponse
	if err := json.Unmarshal(getRec.Body.Bytes(), &hResp); err != nil {
		t.Fatalf("decode GET /api/harnesses: %v", err)
	}
	var ccView, agyView *HarnessView
	for i := range hResp.Harnesses {
		switch hResp.Harnesses[i].ID {
		case harness.ClaudeHarnessID:
			ccView = &hResp.Harnesses[i]
		case harness.AgyHarnessID:
			agyView = &hResp.Harnesses[i]
		}
	}
	if ccView == nil || ccView.Setup == nil || !ccView.Setup.Supported || ccView.Setup.Installed {
		t.Fatalf("expected claude-code setup supported=true installed=false, got %+v", ccView)
	}
	if agyView == nil || agyView.Setup != nil {
		t.Fatalf("expected antigravity setup=nil, got %+v", agyView)
	}

	// 2. Cross-origin CSRF rejection (403) must block both POST and DELETE without mutating settings.json.
	csrfPost := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/harnesses/claude-code/setup", nil)
	csrfPost.Header.Set("Origin", "http://evil.example")
	csrfPostRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(csrfPostRec, csrfPost)
	if csrfPostRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST setup status = %d, want 403", csrfPostRec.Code)
	}

	csrfDel := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:4317/api/harnesses/claude-code/setup", nil)
	csrfDel.Header.Set("Origin", "https://evil.example:4317")
	csrfDelRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(csrfDelRec, csrfDel)
	if csrfDelRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin DELETE setup status = %d, want 403", csrfDelRec.Code)
	}

	// 3. Unknown harness -> 404 JSON error.
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		req := httptest.NewRequest(method, "http://127.0.0.1:4317/api/harnesses/unknown-xyz/setup", nil)
		req.Header.Set("Origin", "http://127.0.0.1:4317")
		rec := httptest.NewRecorder()
		env.srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s unknown harness setup status = %d, want 404", method, rec.Code)
		}
		var errBody map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil || errBody["error"] == "" {
			t.Fatalf("%s unknown harness expected JSON error, got %s", method, rec.Body.String())
		}
	}

	// 4. Unsupported harness (antigravity) -> 400 JSON error.
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		req := httptest.NewRequest(method, "http://127.0.0.1:4317/api/harnesses/antigravity/setup", nil)
		req.Header.Set("Origin", "http://127.0.0.1:4317")
		rec := httptest.NewRecorder()
		env.srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s antigravity setup status = %d, want 400", method, rec.Code)
		}
		var errBody map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil || errBody["error"] == "" {
			t.Fatalf("%s antigravity expected JSON error, got %s", method, rec.Body.String())
		}
	}

	// 5. POST /api/harnesses/claude-code/setup installs shim, creates backup, chains upstream, and updates HarnessView.
	postReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/harnesses/claude-code/setup", nil)
	postReq.Header.Set("Origin", "http://127.0.0.1:4317")
	postRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST claude-code setup status = %d, want 200: %s", postRec.Code, postRec.Body.String())
	}

	var installResp HarnessSetupResponse
	if err := json.Unmarshal(postRec.Body.Bytes(), &installResp); err != nil {
		t.Fatalf("decode POST setup response: %v", err)
	}
	if !installResp.OK {
		t.Fatalf("expected ok=true, got false")
	}
	if installResp.Setup.Action != "installed" || installResp.Setup.ChainedUpstream != "/usr/local/bin/my-statusline" || installResp.Setup.BackupPath == "" {
		t.Fatalf("unexpected setup result: %+v", installResp.Setup)
	}
	if installResp.Harness.ID != harness.ClaudeHarnessID || installResp.Harness.Setup == nil || !installResp.Harness.Setup.Installed {
		t.Fatalf("expected updated harness with setup.installed=true, got %+v", installResp.Harness)
	}
	wantInstalledWarn := "claude-code telemetry shim installed; run any Claude Code prompt to record live quota"
	foundInstalledWarn := false
	for _, w := range installResp.Harness.Warnings {
		if w == wantInstalledWarn {
			foundInstalledWarn = true
		}
	}
	if !foundInstalledWarn {
		t.Fatalf("expected installed warning %q, got %v", wantInstalledWarn, installResp.Harness.Warnings)
	}

	// 6. DELETE /api/harnesses/claude-code/setup cleanly uninstalls shim and restores upstream.
	delReq := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:4317/api/harnesses/claude-code/setup", nil)
	delReq.Header.Set("Origin", "http://localhost:4317")
	delRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE claude-code setup status = %d, want 200: %s", delRec.Code, delRec.Body.String())
	}

	var uninstallResp HarnessSetupResponse
	if err := json.Unmarshal(delRec.Body.Bytes(), &uninstallResp); err != nil {
		t.Fatalf("decode DELETE setup response: %v", err)
	}
	if !uninstallResp.OK {
		t.Fatalf("expected ok=true on uninstall, got false")
	}
	if uninstallResp.Setup.Action != "uninstalled" || uninstallResp.Setup.RestoredUpstream != "/usr/local/bin/my-statusline" {
		t.Fatalf("unexpected uninstall result: %+v", uninstallResp.Setup)
	}
	if uninstallResp.Harness.Setup == nil || uninstallResp.Harness.Setup.Installed {
		t.Fatalf("expected setup.installed=false after uninstall, got %+v", uninstallResp.Harness.Setup)
	}
	wantMissingWarn := "claude-code quota telemetry missing; run 'model-buddy setup claude-code'"
	foundMissingWarn := false
	for _, w := range uninstallResp.Harness.Warnings {
		if w == wantMissingWarn {
			foundMissingWarn = true
		}
	}
	if !foundMissingWarn {
		t.Fatalf("expected missing warning %q after uninstall, got %v", wantMissingWarn, uninstallResp.Harness.Warnings)
	}

	// Verify temp settings.json preserved unrelated key and restored upstream statusLine.
	var finalSettings map[string]any
	if err := store.ReadJSON(env.claudeSettingsPath, &finalSettings); err != nil {
		t.Fatalf("read final temp settings.json: %v", err)
	}
	if finalSettings["theme"] != "dark" {
		t.Fatalf("unrelated key lost: %+v", finalSettings)
	}
	sl, _ := finalSettings["statusLine"].(map[string]any)
	if sl["command"] != "/usr/local/bin/my-statusline" {
		t.Fatalf("upstream command not restored: %+v", sl)
	}
}

func TestAuditEndpointsGetFilterAndDelete(t *testing.T) {
	env := newTestEnv(t)

	// 1. Empty state GET /api/audit.
	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/audit", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/audit empty status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var emptyResp store.AuditListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &emptyResp); err != nil {
		t.Fatalf("decode empty GET /api/audit: %v", err)
	}
	if emptyResp.Total != 0 || emptyResp.Filtered != 0 || len(emptyResp.Entries) != 0 {
		t.Fatalf("unexpected empty audit response: %+v", emptyResp)
	}

	// 2. Seed audit entries and verify GET /api/audit filters & summary.
	auditStore := store.NewAuditStore(env.paths)
	auditStore.Now = func() time.Time { return env.now }

	_, err := auditStore.Append(store.AuditEntry{
		Timestamp:   env.now.Add(-2 * time.Minute),
		DurationMS:  5,
		Prompt:      "Debug race condition in OAuth token refresh",
		QuotaPolicy: "smart",
		Lane:        "hard",
		LaneName:    "Hard / Deep Work",
		Classifier:  "deterministic",
		MatchedTags: []string{"debug", "race condition"},
		Harness:     "claude-code",
		Model:       "opus",
		Effort:      "high",
		QuotaPool:   "claude-main",
		Reason:      "Selected primary choice Claude Code · Claude Opus.",
	})
	if err != nil {
		t.Fatalf("Append 1: %v", err)
	}
	_, err = auditStore.Append(store.AuditEntry{
		Timestamp:   env.now.Add(-1 * time.Minute),
		DurationMS:  8,
		Prompt:      "Refactor billing handler and add unit tests",
		QuotaPolicy: "smart",
		Lane:        "everyday",
		LaneName:    "Everyday Coding",
		Classifier:  "deterministic",
		MatchedTags: []string{"refactor", "unit test"},
		Harness:     "antigravity",
		Model:       "gemini-4-carbon",
		Effort:      "medium",
		QuotaPool:   "agy-gemini",
		Reason:      "Stepped to fallback #2 because Claude Code was running hot.",
		Skipped: []store.AuditSkippedCandidate{
			{Rank: 1, Harness: "claude-code", Model: "sonnet", Effort: "medium", QuotaPool: "claude-main", Reason: "running hot"},
		},
	})
	if err != nil {
		t.Fatalf("Append 2: %v", err)
	}
	_, err = auditStore.Append(store.AuditEntry{
		Timestamp:   env.now,
		DurationMS:  3,
		Prompt:      "Quick grep lookup",
		QuotaPolicy: "smart",
		Lane:        "quick",
		LaneName:    "Quick & Light",
		Classifier:  "deterministic",
		MatchedTags: []string{"grep"},
		Error:       "no_eligible_fallback: all harnesses excluded",
	})
	if err != nil {
		t.Fatalf("Append 3: %v", err)
	}

	// Unfiltered GET /api/audit.
	popRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(popRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/audit", nil))
	if popRec.Code != http.StatusOK {
		t.Fatalf("GET /api/audit populated status = %d, want 200", popRec.Code)
	}
	var popResp store.AuditListResult
	if err := json.Unmarshal(popRec.Body.Bytes(), &popResp); err != nil {
		t.Fatalf("decode populated GET /api/audit: %v", err)
	}
	if popResp.Total != 3 || popResp.Filtered != 3 || len(popResp.Entries) != 3 {
		t.Fatalf("unexpected populated audit counts: total=%d filtered=%d len=%d", popResp.Total, popResp.Filtered, len(popResp.Entries))
	}
	if popResp.Summary.Fallbacks != 1 || popResp.Summary.Errors != 1 || popResp.Summary.ByHarness["claude-code"] != 1 || popResp.Summary.ByHarness["antigravity"] != 1 {
		t.Fatalf("unexpected audit summary: %+v", popResp.Summary)
	}
	if popResp.Entries[0].Lane != "quick" || popResp.Entries[2].Lane != "hard" {
		t.Fatalf("expected newest-first order, got lanes [%s, %s, %s]", popResp.Entries[0].Lane, popResp.Entries[1].Lane, popResp.Entries[2].Lane)
	}

	// Filtered GET /api/audit?lane=everyday&harness=antigravity&q=billing&limit=5.
	fltRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(fltRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/audit?lane=everyday&harness=antigravity&q=billing&limit=5", nil))
	if fltRec.Code != http.StatusOK {
		t.Fatalf("GET /api/audit filtered status = %d, want 200", fltRec.Code)
	}
	var fltResp store.AuditListResult
	if err := json.Unmarshal(fltRec.Body.Bytes(), &fltResp); err != nil {
		t.Fatalf("decode filtered GET /api/audit: %v", err)
	}
	if fltResp.Total != 3 || fltResp.Filtered != 1 || len(fltResp.Entries) != 1 || fltResp.Entries[0].Model != "gemini-4-carbon" {
		t.Fatalf("unexpected filtered audit response: %+v", fltResp)
	}

	// Invalid limit -> 400.
	badLimitRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(badLimitRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/audit?limit=abc", nil))
	if badLimitRec.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/audit invalid limit status = %d, want 400", badLimitRec.Code)
	}

	// 3. Cross-origin DELETE /api/audit -> 403 Forbidden and data remains intact.
	crossDel := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:4317/api/audit", nil)
	crossDel.Header.Set("Origin", "http://evil.example")
	crossRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(crossRec, crossDel)
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin DELETE /api/audit status = %d, want 403", crossRec.Code)
	}

	// 4. Same-origin DELETE /api/audit -> 200 {ok:true} and clears log.
	okDel := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:4317/api/audit", nil)
	okDel.Header.Set("Origin", "http://127.0.0.1:4317")
	okRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(okRec, okDel)
	if okRec.Code != http.StatusOK {
		t.Fatalf("same-origin DELETE /api/audit status = %d, want 200: %s", okRec.Code, okRec.Body.String())
	}
	var delResp map[string]bool
	if err := json.Unmarshal(okRec.Body.Bytes(), &delResp); err != nil || !delResp["ok"] {
		t.Fatalf("unexpected DELETE /api/audit body: %s", okRec.Body.String())
	}

	afterRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(afterRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/api/audit", nil))
	var afterResp store.AuditListResult
	_ = json.Unmarshal(afterRec.Body.Bytes(), &afterResp)
	if afterResp.Total != 0 || len(afterResp.Entries) != 0 {
		t.Fatalf("expected empty audit log after DELETE, got %+v", afterResp)
	}
}

func TestSimulateCodexPoolAndEmbeddedAssets(t *testing.T) {
	env := newTestEnv(t)

	// Embedded HTML and JS must expose Codex simulator controls and codex-main pool.
	htmlRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(htmlRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/", nil))
	if htmlRec.Code != http.StatusOK || !strings.Contains(htmlRec.Body.String(), `id="sCodex"`) {
		t.Fatalf("embedded index.html missing sCodex slider (status=%d)", htmlRec.Code)
	}

	jsRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4317/assets/app.js", nil))
	if jsRec.Code != http.StatusOK || !strings.Contains(jsRec.Body.String(), `'codex-main'`) {
		t.Fatalf("embedded app.js missing codex-main pool support (status=%d)", jsRec.Code)
	}

	// Simulate with codex as primary candidate: hot codex-main skips to fallback, cool codex-main picks codex.
	simHot := `{
		"prompt": "Debug race condition",
		"policy": "smart",
		"enabled": {"codex": true, "claude-code": true, "antigravity": true},
		"lanes": [{
			"id": "hard",
			"name": "Hard",
			"tags": ["debug", "race condition"],
			"fallbacks": [
				{"harness": "codex", "model": "gpt-6.3-astra", "effort": "high"},
				{"harness": "claude-code", "model": "opus", "effort": "high"}
			]
		}],
		"pools": {
			"codex-main":  {"used": 85, "days_left": 3.5, "burst_5h": 20},
			"claude-main": {"used": 20, "days_left": 3.5, "burst_5h": 10}
		}
	}`
	hotRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(hotRec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/simulate", strings.NewReader(simHot)))
	if hotRec.Code != http.StatusOK {
		t.Fatalf("POST /api/simulate hot codex status = %d: %s", hotRec.Code, hotRec.Body.String())
	}
	var hotResp SimulateResponse
	if err := json.Unmarshal(hotRec.Body.Bytes(), &hotResp); err != nil {
		t.Fatalf("decode hot codex simulate: %v", err)
	}
	if hotResp.Harness != "claude-code" || len(hotResp.Skipped) != 1 || hotResp.Skipped[0].QuotaPool != "codex-main" {
		t.Fatalf("expected hot codex-main to spill to claude-code, got harness=%q skipped=%+v", hotResp.Harness, hotResp.Skipped)
	}

	simCool := strings.Replace(simHot, `"used": 85`, `"used": 25`, 1)
	coolRec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(coolRec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4317/api/simulate", strings.NewReader(simCool)))
	if coolRec.Code != http.StatusOK {
		t.Fatalf("POST /api/simulate cool codex status = %d: %s", coolRec.Code, coolRec.Body.String())
	}
	var coolResp SimulateResponse
	if err := json.Unmarshal(coolRec.Body.Bytes(), &coolResp); err != nil {
		t.Fatalf("decode cool codex simulate: %v", err)
	}
	if coolResp.Harness != "codex" || coolResp.QuotaPool != "codex-main" {
		t.Fatalf("expected cool codex-main to pick codex, got harness=%q pool=%q", coolResp.Harness, coolResp.QuotaPool)
	}
}
