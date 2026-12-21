package ui

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/crathgeb/model-buddy/internal/classifier"
	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/engine"
	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/quota"
	"github.com/crathgeb/model-buddy/internal/store"
	"github.com/crathgeb/model-buddy/internal/sysone"
	"github.com/crathgeb/model-buddy/internal/update"
)

const (
	DefaultHost    = "127.0.0.1"
	DefaultPort    = 4317
	maxRequestBody = 1 << 20 // 1 MiB
	// discoverRetryAfter stops the 3s telemetry poll from re-running discovery
	// that has just failed.
	discoverRetryAfter = time.Minute
)

//go:embed assets/*
var embeddedAssets embed.FS

// RegistryFactory builds a harness Registry for a given config and state store.
type RegistryFactory func(paths store.Paths, inflight *store.InflightStore, cfg *config.Config) *harness.Registry

// Options configures the local Web UI HTTP server.
type Options struct {
	Host             string
	Port             int
	AllowNonLoopback bool
	ConfigPath       string
	Paths            store.Paths
	RegistryFactory  RegistryFactory
	SysOne           *sysone.Manager
	Now              func() time.Time

	// Self-update (see update.go). Version is the running build's version
	// ("dev" for local builds); Executable is the path of the running binary;
	// ReleaseSource defaults to the production GitHub source; Restart is
	// invoked after a successful install with the executable to re-exec and an
	// unlock func for the still-held install lock.
	Version       string
	Commit        string
	BuildDate     string
	Executable    string
	ReleaseSource update.Source
	Restart       func(exe string, unlock func() error)
}

// Server serves the embedded Quiet Utility Web UI and local JSON API.
type Server struct {
	host            string
	port            atomic.Int64
	configPath      string
	paths           store.Paths
	registryFactory RegistryFactory
	sysOne          *sysone.Manager
	nowFn           func() time.Time

	upd updateState

	mu      sync.Mutex
	handler http.Handler

	catalogMu       sync.Mutex
	catalogFailures map[string]catalogFailure
}

type catalogFailure struct {
	at  time.Time
	cat harness.Catalog
}

// ConfigResponse is returned by GET /api/config.
type ConfigResponse struct {
	Config     *config.Config `json:"config"`
	ConfigPath string         `json:"config_path"`
	YAML       string         `json:"yaml"`
	// StarterLanes lists lanes that have no saved models and were filled from
	// discovery for display. They are saved only if the user saves.
	StarterLanes []string `json:"starter_lanes"`
}

// SaveConfigResponse is returned by PUT /api/config.
type SaveConfigResponse struct {
	OK           bool           `json:"ok"`
	Config       *config.Config `json:"config"`
	YAML         string         `json:"yaml"`
	StarterLanes []string       `json:"starter_lanes"`
}

// HarnessSetupView describes optional interactive telemetry setup for a harness.
type HarnessSetupView struct {
	Supported   bool   `json:"supported"`
	Installed   bool   `json:"installed"`
	ActionLabel string `json:"action_label,omitempty"`
	Description string `json:"description,omitempty"`
}

// HarnessView is the per-harness payload returned by GET /api/harnesses and
// POST /api/harnesses/{id}/refresh.
type HarnessView struct {
	ID           string              `json:"id"`
	Name         string              `json:"name"`
	Enabled      bool                `json:"enabled"`
	SourceLabel  string              `json:"source_label"`
	DiscoveryCmd string              `json:"discovery_cmd"`
	LastSynced   string              `json:"last_synced"`
	Pools        []quota.PoolState   `json:"pools"`
	Models       []harness.ModelSpec `json:"models"`
	ModelsStale  bool                `json:"models_stale"`
	Warnings     []string            `json:"warnings"`
	Setup        *HarnessSetupView   `json:"setup,omitempty"`
}

// HarnessSetupResponse is returned by POST and DELETE /api/harnesses/{id}/setup.
type HarnessSetupResponse struct {
	OK      bool                      `json:"ok"`
	Setup   harness.ClaudeSetupResult `json:"setup"`
	Harness HarnessView               `json:"harness"`
}

// HarnessesResponse is returned by GET /api/harnesses.
type HarnessesResponse struct {
	Harnesses []HarnessView `json:"harnesses"`
}

// QuotaResponse is returned by GET /api/quota.
type QuotaResponse struct {
	Pools         []quota.PoolState `json:"pools"`
	InflightCount int               `json:"inflight_count"`
}

// SimulateHTTPRequest extends engine.SimulateRequest with optional preview fields.
type SimulateHTTPRequest struct {
	engine.SimulateRequest
	DefaultLane string                  `json:"default_lane,omitempty"`
	LLM         *config.LLMConfig       `json:"llm,omitempty"`
	SystemOne   *config.SystemOneConfig `json:"system_one,omitempty"`
}

// SimulateResponse is returned by POST /api/simulate.
type SimulateResponse struct {
	*engine.PickResult
	YAML  string `json:"yaml"`
	Error string `json:"error,omitempty"`
}

// IsLoopbackHost reports whether host refers to a loopback interface.
func IsLoopbackHost(host string) bool {
	h := strings.TrimSpace(host)
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	if h == "" {
		return true
	}
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// ValidateBindHost refuses non-loopback hosts unless allowNonLoopback is true.
func ValidateBindHost(host string, allowNonLoopback bool) error {
	h := strings.TrimSpace(host)
	if h == "" {
		return nil
	}
	if !IsLoopbackHost(h) && !allowNonLoopback {
		return fmt.Errorf("refusing to bind non-loopback host %q without explicit --host flag", h)
	}
	return nil
}

// NewServer creates and initializes a Server after validating bind options.
func NewServer(opts Options) (*Server, error) {
	host := strings.TrimSpace(opts.Host)
	if host == "" {
		host = DefaultHost
	}
	if err := ValidateBindHost(host, opts.AllowNonLoopback); err != nil {
		return nil, err
	}
	if opts.Port < 0 || opts.Port > 65535 {
		return nil, fmt.Errorf("invalid port %d (must be between 0 and 65535)", opts.Port)
	}

	paths := opts.Paths
	if paths.ConfigDir == "" && paths.StateDir == "" {
		paths = store.DefaultPaths()
	}
	cfgPath := strings.TrimSpace(opts.ConfigPath)
	if cfgPath == "" {
		cfgPath = paths.ConfigFile()
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	regFactory := opts.RegistryFactory
	if regFactory == nil {
		regFactory = defaultRegistryFactory
	}
	sysOneMgr := opts.SysOne
	if sysOneMgr == nil {
		sysOneMgr = sysone.NewManager(paths)
		sysOneMgr.Now = nowFn
	}

	s := &Server{
		host:            host,
		configPath:      cfgPath,
		paths:           paths,
		registryFactory: regFactory,
		sysOne:          sysOneMgr,
		nowFn:           nowFn,
		catalogFailures: map[string]catalogFailure{},
	}
	s.initUpdate(opts)
	s.port.Store(int64(opts.Port))
	s.handler = s.buildHandler()
	return s, nil
}

func defaultRegistryFactory(paths store.Paths, inflight *store.InflightStore, cfg *config.Config) *harness.Registry {
	return harness.RegistryForConfig(paths, inflight, cfg)
}

// Handler returns the root http.Handler (including CSRF Origin guard).
func (s *Server) Handler() http.Handler {
	return s.handler
}

// Host returns the configured bind host.
func (s *Server) Host() string {
	return s.host
}

// Port returns the active port (updated when Listen binds an ephemeral port).
func (s *Server) Port() int {
	return int(s.port.Load())
}

// SetPort updates the expected server port for Origin checks (e.g. in tests).
func (s *Server) SetPort(port int) {
	s.port.Store(int64(port))
}

// Listen binds a TCP listener on host:port and updates s.Port() with the actual bound port.
func (s *Server) Listen() (net.Listener, string, error) {
	port := s.Port()
	addr := net.JoinHostPort(s.host, strconv.Itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, "", err
	}
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.port.Store(int64(tcpAddr.Port))
	}
	urlHost := s.host
	if strings.Contains(urlHost, ":") && !strings.HasPrefix(urlHost, "[") {
		urlHost = "[" + urlHost + "]"
	}
	baseURL := fmt.Sprintf("http://%s:%d", urlHost, s.Port())
	return ln, baseURL, nil
}

// ListenAndServe binds the configured address and serves until ctx is canceled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, _, err := s.Listen()
	if err != nil {
		return err
	}
	return s.Serve(ctx, ln)
}

// Serve serves HTTP requests on ln until ctx is canceled, then shuts down cleanly.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.port.Store(int64(tcpAddr.Port))
	}

	httpSrv := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		// WriteTimeout is intentionally omitted (0) so long-running System One
		// installs (downloading ~1.6 GB model weights) are never cut off mid-request.
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
		return <-errCh
	case err := <-errCh:
		return err
	}
}

func (s *Server) now() time.Time {
	return s.nowFn().UTC()
}

func (s *Server) buildHandler() http.Handler {
	mux := http.NewServeMux()

	assetsSub, err := fs.Sub(embeddedAssets, "assets")
	if err != nil {
		panic(fmt.Sprintf("embed assets sub-fs: %v", err))
	}
	fileServer := http.StripPrefix("/assets/", http.FileServer(http.FS(assetsSub)))

	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.Handle("GET /assets/", fileServer)
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("PUT /api/config", s.handlePutConfig)
	mux.HandleFunc("GET /api/harnesses", s.handleGetHarnesses)
	mux.HandleFunc("POST /api/harnesses/{id}/refresh", s.handleRefreshHarness)
	mux.HandleFunc("POST /api/harnesses/{id}/setup", s.handleSetupHarness)
	mux.HandleFunc("DELETE /api/harnesses/{id}/setup", s.handleUninstallHarnessSetup)
	mux.HandleFunc("GET /api/version", s.handleGetVersion)
	mux.HandleFunc("GET /api/update", s.handleGetUpdate)
	mux.HandleFunc("POST /api/update", s.handlePostUpdate)
	mux.HandleFunc("GET /api/quota", s.handleGetQuota)
	mux.HandleFunc("POST /api/simulate", s.handleSimulate)
	mux.HandleFunc("GET /api/audit", s.handleGetAudit)
	mux.HandleFunc("DELETE /api/audit", s.handleDeleteAudit)
	mux.HandleFunc("GET /api/system-one", s.handleGetSystemOne)
	mux.HandleFunc("POST /api/system-one/{id}/install", s.handleInstallSystemOne)
	mux.HandleFunc("POST /api/system-one/{id}/start", s.handleStartSystemOne)
	mux.HandleFunc("DELETE /api/system-one/{id}", s.handleDeleteSystemOne)

	return s.originGuard(mux)
}

func (s *Server) originGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut, http.MethodPost, http.MethodDelete, http.MethodPatch:
			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
				if !s.isAllowedOrigin(origin, r.Host) {
					writeJSONError(w, http.StatusForbidden, "forbidden origin")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) isAllowedOrigin(origin, reqHost string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if u.Path != "" {
		return false
	}

	expectedPort := ""
	if p := s.Port(); p > 0 {
		expectedPort = strconv.Itoa(p)
	} else if reqHost != "" {
		if _, hp, err := net.SplitHostPort(reqHost); err == nil {
			expectedPort = hp
		}
	}

	originPort := u.Port()
	if expectedPort != "" {
		if originPort == "" && expectedPort == "80" {
			// Implicit default HTTP port matches port 80.
		} else if originPort != expectedPort {
			return false
		}
	} else if originPort != "" {
		return false
	}

	originHost := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if originHost == "" {
		return false
	}
	if originHost == "127.0.0.1" || originHost == "localhost" || originHost == "::1" {
		return true
	}

	boundHost := strings.ToLower(strings.Trim(strings.TrimSpace(s.host), "[]"))
	return boundHost != "" && originHost == boundHost
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	data, err := embeddedAssets.ReadFile("assets/index.html")
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "embedded index.html missing")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// resolveCatalog wraps harness.ResolveCatalog for the long-running server. It
// runs one discovery at a time, so parallel page-load requests share a result,
// and reuses a recent failure instead of retrying on every poll.
func (s *Server) resolveCatalog(ctx context.Context, adapter harness.HarnessAdapter, forceRefresh bool) harness.Catalog {
	s.catalogMu.Lock()
	defer s.catalogMu.Unlock()

	id := adapter.ID()
	now := s.now()
	mode := harness.CatalogAuto
	if forceRefresh {
		mode = harness.CatalogRefresh
	} else if f, ok := s.catalogFailures[id]; ok && now.Sub(f.at) < discoverRetryAfter {
		return f.cat
	}
	cat := harness.ResolveCatalog(ctx, s.paths, adapter, mode, now)
	delete(s.catalogFailures, id)
	if len(cat.Warnings) > 0 && ctx.Err() == nil {
		s.catalogFailures[id] = catalogFailure{at: now, cat: cat}
	}
	return cat
}

// fillStarterLanes fills lanes that have no saved models, for display only.
func (s *Server) fillStarterLanes(ctx context.Context, cfg *config.Config) (*config.Config, []string) {
	if !engine.NeedsStarter(cfg.Lanes) {
		return cfg, []string{}
	}
	inflight := store.NewInflightStore(s.paths)
	inflight.Now = s.nowFn
	reg := s.registryFactory(s.paths, inflight, cfg)
	order := engine.EnabledHarnesses(cfg, reg)
	catalogs := make(map[string]harness.Catalog, len(order))
	for _, id := range order {
		if adapter, ok := reg.Get(id); ok {
			catalogs[id] = s.resolveCatalog(ctx, adapter, false)
		}
	}
	return engine.FillStarterLanes(cfg, order, catalogs)
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cfg, err := config.Load(s.configPath)
	s.mu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cfg, starterLanes := s.fillStarterLanes(r.Context(), cfg)
	yamlBytes, err := config.MarshalYAML(cfg)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ConfigResponse{
		Config:     cfg,
		ConfigPath: s.configPath,
		YAML:       string(yamlBytes),

		StarterLanes: starterLanes,
	})
}

func (s *Server) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	var cfg config.Config
	if err := decodeJSONBody(w, r, &cfg); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := cfg.ValidateAndNormalize(); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.Lock()
	err := config.Save(s.configPath, &cfg)
	s.mu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	view, starterLanes := s.fillStarterLanes(r.Context(), &cfg)
	yamlBytes, err := config.MarshalYAML(view)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, SaveConfigResponse{
		OK:           true,
		Config:       view,
		YAML:         string(yamlBytes),
		StarterLanes: starterLanes,
	})
}

func (s *Server) handleGetHarnesses(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cfg, err := config.Load(s.configPath)
	s.mu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	inflight := store.NewInflightStore(s.paths)
	inflight.Now = s.nowFn
	activeRes, err := inflight.Active()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	reg := s.registryFactory(s.paths, inflight, cfg)
	adapters := reg.All()
	views := make([]HarnessView, 0, len(adapters))
	for _, adapter := range adapters {
		views = append(views, s.buildHarnessView(r.Context(), adapter, cfg, activeRes, false))
	}

	writeJSON(w, http.StatusOK, HarnessesResponse{Harnesses: views})
}

func (s *Server) handleRefreshHarness(w http.ResponseWriter, r *http.Request) {
	harnessID := strings.TrimSpace(r.PathValue("id"))
	if harnessID == "" {
		writeJSONError(w, http.StatusNotFound, "missing harness id")
		return
	}

	s.mu.Lock()
	cfg, err := config.Load(s.configPath)
	s.mu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	inflight := store.NewInflightStore(s.paths)
	inflight.Now = s.nowFn
	activeRes, err := inflight.Active()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	reg := s.registryFactory(s.paths, inflight, cfg)
	adapter, ok := reg.Get(harnessID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, fmt.Sprintf("unknown harness %q", harnessID))
		return
	}

	view := s.buildHarnessView(r.Context(), adapter, cfg, activeRes, true)
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleSetupHarness(w http.ResponseWriter, r *http.Request) {
	s.handleHarnessSetup(w, r, false)
}

func (s *Server) handleUninstallHarnessSetup(w http.ResponseWriter, r *http.Request) {
	s.handleHarnessSetup(w, r, true)
}

func (s *Server) handleHarnessSetup(w http.ResponseWriter, r *http.Request, uninstall bool) {
	harnessID := strings.TrimSpace(r.PathValue("id"))
	if harnessID == "" {
		writeJSONError(w, http.StatusNotFound, "missing harness id")
		return
	}

	s.mu.Lock()
	cfg, err := config.Load(s.configPath)
	s.mu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	inflight := store.NewInflightStore(s.paths)
	inflight.Now = s.nowFn
	activeRes, err := inflight.Active()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	reg := s.registryFactory(s.paths, inflight, cfg)
	adapter, ok := reg.Get(harnessID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, fmt.Sprintf("unknown harness %q", harnessID))
		return
	}

	cc, ok := adapter.(*harness.ClaudeCodeAdapter)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("harness %q does not support interactive telemetry setup", harnessID))
		return
	}

	s.mu.Lock()
	setupRes, err := cc.SetupStatusline(uninstall)
	s.mu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	view := s.buildHarnessView(r.Context(), adapter, cfg, activeRes, false)
	writeJSON(w, http.StatusOK, HarnessSetupResponse{
		OK:      true,
		Setup:   setupRes,
		Harness: view,
	})
}

func (s *Server) handleGetQuota(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cfg, err := config.Load(s.configPath)
	s.mu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	inflight := store.NewInflightStore(s.paths)
	inflight.Now = s.nowFn
	activeRes, err := inflight.Active()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	now := s.now()
	reg := s.registryFactory(s.paths, inflight, cfg)
	pools := make([]quota.PoolState, 0)

	for _, adapter := range reg.All() {
		snaps, _ := s.fetchHarnessSnapshots(r.Context(), adapter, false)
		for _, snap := range snaps {
			pools = append(pools, quota.Evaluate(snap, now, activeRes))
		}
	}

	writeJSON(w, http.StatusOK, QuotaResponse{
		Pools:         pools,
		InflightCount: len(activeRes),
	})
}

func (s *Server) handleSimulate(w http.ResponseWriter, r *http.Request) {
	var req SimulateHTTPRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.Lock()
	baseCfg, err := config.Load(s.configPath)
	s.mu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Apply optional extra preview overrides onto a cloned base config.
	simBase := cloneConfig(baseCfg)
	if req.DefaultLane != "" {
		simBase.DefaultLane = req.DefaultLane
	}
	if req.LLM != nil {
		simBase.Classifier.LLM = *req.LLM
	}
	if req.SystemOne != nil {
		simBase.Classifier.SystemOne = *req.SystemOne
	}

	// Build preview config mirroring engine.Simulate mutations so YAML preview matches exactly.
	previewCfg := cloneConfig(simBase)
	if req.Policy != "" {
		previewCfg.QuotaPolicy = req.Policy
	}
	if req.Classifier != "" {
		previewCfg.Classifier.Mode = req.Classifier
	}
	if len(req.Lanes) > 0 {
		previewCfg.Lanes = req.Lanes
	}
	for hID, enabled := range req.Enabled {
		hc := previewCfg.Harnesses[hID]
		hc.Enabled = enabled
		previewCfg.Harnesses[hID] = hc
	}
	if err := previewCfg.ValidateAndNormalize(); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	yamlBytes, err := config.MarshalYAML(previewCfg)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Construct Engine with nil InflightStore to guarantee zero side effects on inflight.json.
	reg := s.registryFactory(s.paths, nil, previewCfg)
	eng := engine.New(simBase, s.paths, reg, nil)
	eng.Now = s.nowFn

	res, err := eng.Simulate(r.Context(), req.SimulateRequest)
	if err != nil {
		switch {
		case errors.Is(err, classifier.ErrUnknownLane), errors.Is(err, engine.ErrUnknownHarness):
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		case errors.Is(err, engine.ErrNoEligibleFallback):
			cls := classifier.NewForConfigWithPaths(previewCfg.Classifier, s.paths)
			clsRes, _ := cls.Classify(r.Context(), classifier.ClassifyRequest{
				Prompt:       req.Prompt,
				ExplicitLane: req.ExplicitLane,
				ExplicitTags: req.ExplicitTags,
			}, previewCfg.Lanes, previewCfg.DefaultLane)
			matched := clsRes.MatchedTags
			if matched == nil {
				matched = []string{}
			}
			writeJSON(w, http.StatusOK, SimulateResponse{
				PickResult: &engine.PickResult{
					Lane:                     clsRes.LaneID,
					MatchedTags:              matched,
					Classifier:               clsRes.ClassifierUsed,
					ClassifierFallbackReason: clsRes.FallbackReason,
					Critical:                 req.Critical,
					Reason:                   err.Error(),
					CLIFlags:                 []string{},
					Command:                  []string{},
					Skipped:                  []engine.SkippedCandidate{},
					Fallbacks:                []engine.FallbackSummary{},
					Warnings:                 []string{},
				},
				YAML:  string(yamlBytes),
				Error: engine.ErrNoEligibleFallback.Error(),
			})
			return
		default:
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	writeJSON(w, http.StatusOK, SimulateResponse{
		PickResult: res,
		YAML:       string(yamlBytes),
	})
}

func (s *Server) handleGetAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var limit int
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || n < 0 {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid limit %q", rawLimit))
			return
		}
		limit = n
	}

	audit := store.NewAuditStore(s.paths)
	audit.Now = s.nowFn

	res, err := audit.List(store.AuditFilter{
		Lane:    q.Get("lane"),
		Harness: q.Get("harness"),
		Query:   q.Get("q"),
		Limit:   limit,
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteAudit(w http.ResponseWriter, r *http.Request) {
	audit := store.NewAuditStore(s.paths)
	audit.Now = s.nowFn
	if err := audit.Clear(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type installSystemOneRequest struct {
	APIKeyEnv string `json:"api_key_env,omitempty"`
	Endpoint  string `json:"endpoint,omitempty"`
}

type startSystemOneRequest struct {
	Activate bool `json:"activate,omitempty"`
}

func (s *Server) handleGetSystemOne(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cfg, err := config.Load(s.configPath)
	s.mu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	status := s.sysOne.Status(r.Context(), cfg.Classifier.SystemOne)
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleInstallSystemOne(w http.ResponseWriter, r *http.Request) {
	modelID := strings.TrimSpace(r.PathValue("id"))
	if _, ok := sysone.CatalogByID(modelID); !ok {
		writeJSONError(w, http.StatusNotFound, fmt.Sprintf("unknown system-one model %q", modelID))
		return
	}

	var req installSystemOneRequest
	if err := decodeOptionalJSONBody(w, r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	installCtx, cancel := context.WithTimeout(r.Context(), sysone.DefaultInstallTimeout)
	defer cancel()

	manifest, err := s.sysOne.Install(installCtx, modelID, sysone.InstallOptions{
		APIKeyEnv: req.APIKeyEnv,
		Endpoint:  req.Endpoint,
	})
	if err != nil {
		switch {
		case errors.Is(err, sysone.ErrUnknownModel):
			writeJSONError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, sysone.ErrInvalidInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	s.mu.Lock()
	cfg, loadErr := config.Load(s.configPath)
	if loadErr != nil {
		s.mu.Unlock()
		writeJSONError(w, http.StatusInternalServerError, loadErr.Error())
		return
	}
	cfg.Classifier.SystemOne.ActiveModel = manifest.ID
	cfg.Classifier.SystemOne.Endpoint = manifest.Endpoint
	if manifest.APIKeyEnv != "" {
		cfg.Classifier.SystemOne.APIKeyEnv = manifest.APIKeyEnv
	}
	if !manifest.Hosted && cfg.Classifier.SystemOne.TimeoutMS < config.DefaultSystemOneTimeoutMS {
		cfg.Classifier.SystemOne.TimeoutMS = config.DefaultSystemOneTimeoutMS
	}
	saveErr := config.Save(s.configPath, cfg)
	sysOneCfg := cfg.Classifier.SystemOne
	s.mu.Unlock()
	if saveErr != nil {
		writeJSONError(w, http.StatusInternalServerError, saveErr.Error())
		return
	}

	status := s.sysOne.Status(r.Context(), sysOneCfg)
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleStartSystemOne(w http.ResponseWriter, r *http.Request) {
	modelID := strings.TrimSpace(r.PathValue("id"))
	if _, ok := sysone.CatalogByID(modelID); !ok {
		writeJSONError(w, http.StatusNotFound, fmt.Sprintf("unknown system-one model %q", modelID))
		return
	}

	var req startSystemOneRequest
	if err := decodeOptionalJSONBody(w, r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	manifest, err := s.sysOne.LoadManifest(modelID)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("system-one model %q is not installed", modelID))
		return
	}

	startCtx, cancel := context.WithTimeout(r.Context(), sysone.DefaultInstallTimeout)
	defer cancel()

	// For hosted models (jev-api), allow activating even if API key env is not yet exported.
	if !manifest.Hosted {
		if err := s.sysOne.EnsureStarted(startCtx, modelID); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	s.mu.Lock()
	cfg, loadErr := config.Load(s.configPath)
	if loadErr != nil {
		s.mu.Unlock()
		writeJSONError(w, http.StatusInternalServerError, loadErr.Error())
		return
	}
	if req.Activate {
		cfg.Classifier.SystemOne.ActiveModel = manifest.ID
		cfg.Classifier.SystemOne.Endpoint = manifest.Endpoint
		if manifest.APIKeyEnv != "" {
			cfg.Classifier.SystemOne.APIKeyEnv = manifest.APIKeyEnv
		}
		if saveErr := config.Save(s.configPath, cfg); saveErr != nil {
			s.mu.Unlock()
			writeJSONError(w, http.StatusInternalServerError, saveErr.Error())
			return
		}
	}
	sysOneCfg := cfg.Classifier.SystemOne
	s.mu.Unlock()

	status := s.sysOne.Status(r.Context(), sysOneCfg)
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleDeleteSystemOne(w http.ResponseWriter, r *http.Request) {
	modelID := strings.TrimSpace(r.PathValue("id"))
	if _, ok := sysone.CatalogByID(modelID); !ok {
		writeJSONError(w, http.StatusNotFound, fmt.Sprintf("unknown system-one model %q", modelID))
		return
	}

	if _, err := s.sysOne.Remove(modelID); err != nil {
		if errors.Is(err, sysone.ErrUnknownModel) {
			writeJSONError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.mu.Lock()
	cfg, loadErr := config.Load(s.configPath)
	if loadErr != nil {
		s.mu.Unlock()
		writeJSONError(w, http.StatusInternalServerError, loadErr.Error())
		return
	}
	if cfg.Classifier.SystemOne.ActiveModel == modelID {
		cfg.Classifier.SystemOne.ActiveModel = ""
		cfg.Classifier.SystemOne.Endpoint = ""
		if saveErr := config.Save(s.configPath, cfg); saveErr != nil {
			s.mu.Unlock()
			writeJSONError(w, http.StatusInternalServerError, saveErr.Error())
			return
		}
	}
	sysOneCfg := cfg.Classifier.SystemOne
	s.mu.Unlock()

	status := s.sysOne.Status(r.Context(), sysOneCfg)
	writeJSON(w, http.StatusOK, status)
}

func decodeOptionalJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	limited := http.MaxBytesReader(w, r.Body, maxRequestBody)
	dec := json.NewDecoder(limited)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("invalid json body: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("invalid json body: unexpected trailing data")
	}
	return nil
}

func (s *Server) buildHarnessView(
	ctx context.Context,
	adapter harness.HarnessAdapter,
	cfg *config.Config,
	activeRes []store.Reservation,
	forceRefresh bool,
) HarnessView {
	hID := adapter.ID()
	now := s.now()
	warnings := make([]string, 0)

	var lastSynced time.Time
	recordSync := func(t time.Time) {
		if !t.IsZero() && t.After(lastSynced) {
			lastSynced = t.UTC()
		}
	}

	// 1. Fetch quota (force live first when refreshing so usage group descriptions are fresh).
	snaps, qWarnings := s.fetchHarnessSnapshots(ctx, adapter, forceRefresh)
	warnings = append(warnings, qWarnings...)

	pools := make([]quota.PoolState, 0, len(snaps))
	for _, snap := range snaps {
		recordSync(snap.FetchedAt)
		pools = append(pools, quota.Evaluate(snap, now, activeRes))
	}

	// 2. Resolve the model catalog.
	cat := s.resolveCatalog(ctx, adapter, forceRefresh)
	warnings = append(warnings, cat.Warnings...)
	recordSync(cat.FetchedAt)
	models := cat.Models
	if models == nil {
		models = []harness.ModelSpec{}
	}

	// 3. Missing-model warnings. Only a complete catalog can prove absence.
	if cat.Complete {
		warnings = append(warnings, engine.CheckCatalogDrift(cfg, map[string][]harness.ModelSpec{hID: models})...)
	}

	syncedStr := ""
	if !lastSynced.IsZero() {
		syncedStr = lastSynced.Format(time.RFC3339)
	}

	var setupView *HarnessSetupView
	if cc, ok := adapter.(*harness.ClaudeCodeAdapter); ok {
		if cc.IsStatuslineInstalled() {
			setupView = &HarnessSetupView{
				Supported:   true,
				Installed:   true,
				ActionLabel: "Uninstall shim",
				Description: "StatusLine telemetry shim is installed in ~/.claude/settings.json.",
			}
		} else {
			setupView = &HarnessSetupView{
				Supported:   true,
				Installed:   false,
				ActionLabel: "Set up telemetry",
				Description: "Non-destructively chains a statusLine shim in ~/.claude/settings.json with automatic backup.",
			}
		}
	}

	return HarnessView{
		ID:           hID,
		Name:         adapter.DisplayName(),
		Enabled:      cfg.HarnessEnabled(hID),
		SourceLabel:  adapter.SourceLabel(),
		DiscoveryCmd: adapter.DiscoveryCmd(),
		LastSynced:   syncedStr,
		Pools:        pools,
		Models:       models,
		ModelsStale:  cat.Stale,
		Warnings:     dedupeStrings(warnings),
		Setup:        setupView,
	}
}

func (s *Server) fetchHarnessSnapshots(ctx context.Context, adapter harness.HarnessAdapter, forceRefresh bool) ([]harness.PoolSnapshot, []string) {
	hID := adapter.ID()
	if forceRefresh {
		snaps, err := adapter.FetchQuota(ctx)
		if err == nil {
			var warnings []string
			if len(snaps) > 0 && snaps[0].Source == "none" {
				if cc, ok := adapter.(*harness.ClaudeCodeAdapter); ok {
					if cc.IsStatuslineInstalled() {
						warnings = append(warnings, "claude-code telemetry shim installed; run any Claude Code prompt to record live quota")
					} else {
						warnings = append(warnings, "claude-code quota telemetry missing; run 'model-buddy setup claude-code'")
					}
				} else if hID == harness.ClaudeHarnessID {
					warnings = append(warnings, "claude-code quota telemetry missing; run 'model-buddy setup claude-code'")
				} else {
					warnings = append(warnings, fmt.Sprintf("%s quota telemetry unavailable", hID))
				}
			}
			return snaps, warnings
		}

		warnings := []string{fmt.Sprintf("%s quota refresh failed: %v", hID, err)}
		if cache, cErr := harness.LoadUsageCache(s.paths, hID); cErr == nil && cache != nil && len(cache.Pools) > 0 {
			stale := make([]harness.PoolSnapshot, len(cache.Pools))
			for i, p := range cache.Pools {
				cp := p
				cp.Stale = true
				stale[i] = cp
			}
			return stale, warnings
		}
		return failOpenSnapshots(hID), warnings
	}

	if swrAdapter, ok := adapter.(harness.SWRQuotaAdapter); ok {
		qRes, err := swrAdapter.FetchQuotaWithMode(ctx, harness.QuotaModeSWR)
		if err != nil {
			return failOpenSnapshots(hID), []string{fmt.Sprintf("%s quota fetch error: %v", hID, err)}
		}
		return qRes.Snapshots, qRes.Warnings
	}

	snaps, err := adapter.FetchQuota(ctx)
	if err != nil {
		return failOpenSnapshots(hID), []string{fmt.Sprintf("%s quota fetch error: %v", hID, err)}
	}
	return snaps, nil
}

func failOpenSnapshots(harnessID string) []harness.PoolSnapshot {
	switch harnessID {
	case harness.ClaudeHarnessID:
		return []harness.PoolSnapshot{
			{
				HarnessID: harnessID,
				PoolID:    harness.ClaudePoolID,
				PoolLabel: harness.ClaudePoolLabel,
				Source:    "none",
				Stale:     true,
			},
		}
	case harness.AgyHarnessID:
		return []harness.PoolSnapshot{
			{
				HarnessID: harnessID,
				PoolID:    harness.AgyGeminiPoolID,
				PoolLabel: "Gemini Models Pool",
				Source:    "none",
				Stale:     true,
			},
			{
				HarnessID: harnessID,
				PoolID:    harness.AgyClaudePoolID,
				PoolLabel: "3rd-Party (Claude) Pool",
				Source:    "none",
				Stale:     true,
			},
		}
	case harness.CodexHarnessID:
		return []harness.PoolSnapshot{
			{
				HarnessID: harnessID,
				PoolID:    harness.CodexPoolID,
				PoolLabel: harness.CodexPoolLabel,
				Source:    "none",
				Stale:     true,
			},
		}
	default:
		return []harness.PoolSnapshot{}
	}
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("request body is empty")
	}
	limited := http.MaxBytesReader(w, r.Body, maxRequestBody)
	dec := json.NewDecoder(limited)
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid json body: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("invalid json body: unexpected trailing data")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"failed to encode json response"}`))
		return
	}
	data = append(data, '\n')
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func cloneConfig(src *config.Config) *config.Config {
	cp := *src
	cp.Harnesses = make(map[string]config.HarnessConfig, len(src.Harnesses))
	for k, v := range src.Harnesses {
		extras := make([]string, len(v.ExtraModels))
		copy(extras, v.ExtraModels)
		hCopy := v
		hCopy.ExtraModels = extras
		cp.Harnesses[k] = hCopy
	}
	cp.Lanes = make([]config.Lane, len(src.Lanes))
	for i, l := range src.Lanes {
		tags := make([]string, len(l.Tags))
		copy(tags, l.Tags)
		fbs := make([]config.Fallback, len(l.Fallbacks))
		copy(fbs, l.Fallbacks)
		l.Tags = tags
		l.Fallbacks = fbs
		cp.Lanes[i] = l
	}
	return &cp
}

func dedupeStrings(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
