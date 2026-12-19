package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/engine"
	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/quota"
	"github.com/crathgeb/model-buddy/internal/store"
)

const (
	ServerName    = "model-buddy"
	ServerVersion = "0.1.0"
)

// Options configures the stdio MCP server dependencies.
type Options struct {
	ConfigPath      string
	Paths           store.Paths
	RegistryFactory func(paths store.Paths, inflight *store.InflightStore, cfg *config.Config) *harness.Registry
	Stderr          io.Writer
	Now             func() time.Time
}

// Server wraps the official Go MCP SDK server backed by model-buddy's decision engine.
type Server struct {
	opts   Options
	logger *slog.Logger
	sdk    *mcpsdk.Server
}

// NewServer creates a configured MCP server exposing recommend_model, quota_status, and list_lanes.
// All server logging is routed strictly to opts.Stderr (defaulting to os.Stderr).
func NewServer(opts Options) *Server {
	if opts.Paths.ConfigDir == "" && opts.Paths.StateDir == "" {
		opts.Paths = store.DefaultPaths()
	}
	if opts.ConfigPath == "" {
		opts.ConfigPath = opts.Paths.ConfigFile()
	}
	if opts.RegistryFactory == nil {
		opts.RegistryFactory = harness.RegistryForConfig
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}

	logger := slog.New(slog.NewTextHandler(opts.Stderr, &slog.HandlerOptions{
		Level: slog.LevelWarn,
	}))

	s := &Server{
		opts:   opts,
		logger: logger,
	}

	s.sdk = mcpsdk.NewServer(
		&mcpsdk.Implementation{
			Name:    ServerName,
			Version: ServerVersion,
		},
		&mcpsdk.ServerOptions{
			Logger: logger,
		},
	)

	s.registerTools()
	return s
}

// Serve runs the MCP server over the provided stdin/stdout streams using
// newline-delimited JSON-RPC 2.0 frames. When stdin/stdout are os.Stdin/os.Stdout
// (or nil), it uses the SDK's StdioTransport directly.
func (s *Server) Serve(ctx context.Context, stdin io.Reader, stdout io.Writer) error {
	var transport mcpsdk.Transport
	if (stdin == nil || stdin == os.Stdin) && (stdout == nil || stdout == os.Stdout) {
		transport = &mcpsdk.StdioTransport{}
	} else {
		if stdin == nil {
			stdin = os.Stdin
		}
		if stdout == nil {
			stdout = os.Stdout
		}
		transport = &mcpsdk.IOTransport{
			Reader: io.NopCloser(stdin),
			Writer: nopWriteCloser{Writer: stdout},
		}
	}
	return s.sdk.Run(ctx, transport)
}

type nopWriteCloser struct {
	io.Writer
}

func (nopWriteCloser) Close() error { return nil }

func (s *Server) registerTools() {
	s.sdk.AddTool(&mcpsdk.Tool{
		Name:        "recommend_model",
		Description: "Select the best (harness, model, effort) tuple for a sub-agent task based on configured routing lanes and live subscription quota pacing.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"prompt":   { "type": "string", "description": "Task description for the sub-agent" },
				"lane":     { "type": "string", "description": "Optional explicit lane ID (bypasses classifier)" },
				"tags":     { "type": "array", "items": { "type": "string" }, "description": "Optional explicit task tags" },
				"critical": { "type": "boolean", "default": false, "description": "Allow consuming reserved quota headroom" },
				"reserve":  { "type": "boolean", "default": true, "description": "Record a short-TTL in-flight reservation" }
			}
		}`),
	}, s.handleRecommendModel)

	s.sdk.AddTool(&mcpsdk.Tool{
		Name:        "quota_status",
		Description: "Return live per-pool weekly and 5-hour quota usage, pace status, reset times, and active in-flight counts across enabled harnesses.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"refresh": { "type": "boolean", "default": false, "description": "Bypass caches and synchronously refresh models and quota" }
			}
		}`),
	}, s.handleQuotaStatus)

	s.sdk.AddTool(&mcpsdk.Tool{
		Name:        "list_lanes",
		Description: "List configured routing lanes, their classification tags, and ordered (harness, model, effort) fallback chains.",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {}
		}`),
	}, s.handleListLanes)
}

type recommendModelArgs struct {
	Prompt   string   `json:"prompt"`
	Lane     string   `json:"lane"`
	Tags     []string `json:"tags"`
	Critical *bool    `json:"critical"`
	Reserve  *bool    `json:"reserve"`
}

func (s *Server) handleRecommendModel(ctx context.Context, req *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	var args recommendModelArgs
	if err := unmarshalArgs(req, &args); err != nil {
		return toolErrorResult(fmt.Errorf("invalid arguments: %w", err)), nil
	}

	critical := false
	if args.Critical != nil {
		critical = *args.Critical
	}
	reserve := true
	if args.Reserve != nil {
		reserve = *args.Reserve
	}

	cfg, err := config.Load(s.opts.ConfigPath)
	if err != nil {
		return toolErrorResult(err), nil
	}

	inflight := store.NewInflightStore(s.opts.Paths)
	inflight.Now = s.opts.Now
	reg := s.opts.RegistryFactory(s.opts.Paths, inflight, cfg)

	eng := engine.New(cfg, s.opts.Paths, reg, inflight)
	eng.Now = s.opts.Now

	res, err := eng.Pick(ctx, engine.PickRequest{
		Prompt:       args.Prompt,
		ExplicitLane: args.Lane,
		ExplicitTags: args.Tags,
		Critical:     critical,
		Reserve:      reserve,
	})
	if err != nil {
		return toolErrorResult(err), nil
	}

	return jsonTextResult(res)
}

type quotaStatusArgs struct {
	Refresh *bool `json:"refresh"`
}

type quotaStatusOutput struct {
	QuotaPolicy    string                `json:"quota_policy"`
	ClassifierMode string                `json:"classifier_mode"`
	InflightCount  int                   `json:"inflight_count"`
	Harnesses      []quotaStatusHarness  `json:"harnesses"`
	Pools          []quota.PoolState     `json:"pools"`
	Warnings       []string              `json:"warnings"`
}

type quotaStatusHarness struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Enabled     bool              `json:"enabled"`
	SourceLabel string            `json:"source_label"`
	ModelCount  int               `json:"model_count"`
	Pools       []quota.PoolState `json:"pools"`
	Warnings    []string          `json:"warnings"`
}

func (s *Server) handleQuotaStatus(ctx context.Context, req *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	var args quotaStatusArgs
	if err := unmarshalArgs(req, &args); err != nil {
		return toolErrorResult(fmt.Errorf("invalid arguments: %w", err)), nil
	}

	refresh := false
	if args.Refresh != nil {
		refresh = *args.Refresh
	}

	cfg, err := config.Load(s.opts.ConfigPath)
	if err != nil {
		return toolErrorResult(err), nil
	}

	now := s.opts.Now().UTC()
	inflight := store.NewInflightStore(s.opts.Paths)
	inflight.Now = s.opts.Now
	activeRes, err := inflight.Active()
	if err != nil {
		return toolErrorResult(err), nil
	}

	reg := s.opts.RegistryFactory(s.opts.Paths, inflight, cfg)
	fetchMode := harness.QuotaModeSWR
	if refresh {
		fetchMode = harness.QuotaModeFresh
	}

	out := quotaStatusOutput{
		QuotaPolicy:    cfg.QuotaPolicy,
		ClassifierMode: cfg.Classifier.Mode,
		InflightCount:  len(activeRes),
		Harnesses:      make([]quotaStatusHarness, 0),
		Pools:          make([]quota.PoolState, 0),
		Warnings:       make([]string, 0),
	}
	catalogs := make(map[string][]harness.ModelSpec)

	for _, adapter := range reg.All() {
		hID := adapter.ID()
		if !cfg.HarnessEnabled(hID) {
			continue
		}

		hv := quotaStatusHarness{
			ID:          hID,
			Name:        adapter.DisplayName(),
			Enabled:     true,
			SourceLabel: adapter.SourceLabel(),
			Pools:       make([]quota.PoolState, 0),
			Warnings:    make([]string, 0),
		}

		var models []harness.ModelSpec
		if refresh {
			discovered, _, dErr := adapter.DiscoverModels(ctx)
			if dErr != nil {
				hv.Warnings = append(hv.Warnings, fmt.Sprintf("%s model discovery failed: %v", hID, dErr))
				if cached, cErr := harness.LoadModelCatalog(s.opts.Paths, hID); cErr == nil && cached != nil {
					models = cached.Models
				}
			} else {
				models = discovered
			}
		} else {
			if cached, cErr := harness.LoadModelCatalog(s.opts.Paths, hID); cErr == nil && cached != nil {
				models = cached.Models
			} else if hID == harness.ClaudeHarnessID || hID == harness.CodexHarnessID {
				if discovered, _, dErr := adapter.DiscoverModels(ctx); dErr == nil {
					models = discovered
				}
			}
		}
		hv.ModelCount = len(models)
		if len(models) > 0 {
			catalogs[hID] = models
		}

		var snaps []harness.PoolSnapshot
		if swrAdapter, ok := adapter.(harness.SWRQuotaAdapter); ok {
			qRes, qErr := swrAdapter.FetchQuotaWithMode(ctx, fetchMode)
			if qErr != nil {
				hv.Warnings = append(hv.Warnings, fmt.Sprintf("%s quota fetch error: %v", hID, qErr))
			} else {
				snaps = qRes.Snapshots
				hv.Warnings = append(hv.Warnings, qRes.Warnings...)
			}
		} else {
			var qErr error
			snaps, qErr = adapter.FetchQuota(ctx)
			if qErr != nil {
				hv.Warnings = append(hv.Warnings, fmt.Sprintf("%s quota fetch error: %v", hID, qErr))
			}
		}

		for _, snap := range snaps {
			evaluated := quota.Evaluate(snap, now, activeRes)
			hv.Pools = append(hv.Pools, evaluated)
			out.Pools = append(out.Pools, evaluated)
		}

		out.Warnings = append(out.Warnings, hv.Warnings...)
		out.Harnesses = append(out.Harnesses, hv)
	}

	out.Warnings = append(out.Warnings, engine.CheckCatalogDrift(cfg, catalogs)...)
	return jsonTextResult(out)
}

type listLanesOutput struct {
	DefaultLane    string        `json:"default_lane"`
	QuotaPolicy    string        `json:"quota_policy"`
	ClassifierMode string        `json:"classifier_mode"`
	Lanes          []config.Lane `json:"lanes"`
}

func (s *Server) handleListLanes(_ context.Context, req *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
	var empty map[string]any
	if err := unmarshalArgs(req, &empty); err != nil {
		return toolErrorResult(fmt.Errorf("invalid arguments: %w", err)), nil
	}

	cfg, err := config.Load(s.opts.ConfigPath)
	if err != nil {
		return toolErrorResult(err), nil
	}

	return jsonTextResult(listLanesOutput{
		DefaultLane:    cfg.DefaultLane,
		QuotaPolicy:    cfg.QuotaPolicy,
		ClassifierMode: cfg.Classifier.Mode,
		Lanes:          cfg.Lanes,
	})
}

func unmarshalArgs(req *mcpsdk.CallToolRequest, dst any) error {
	if req == nil || req.Params == nil || len(req.Params.Arguments) == 0 {
		return nil
	}
	raw := req.Params.Arguments
	if string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func jsonTextResult(v any) (*mcpsdk.CallToolResult, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal tool result: %w", err)
	}
	return &mcpsdk.CallToolResult{
		Content: []mcpsdk.Content{
			&mcpsdk.TextContent{Text: string(data)},
		},
	}, nil
}

func toolErrorResult(err error) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{
		IsError: true,
		Content: []mcpsdk.Content{
			&mcpsdk.TextContent{Text: err.Error()},
		},
	}
}
