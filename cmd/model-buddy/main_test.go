package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/store"
)

func newTestCodexCLIDeps(t *testing.T, now time.Time, rpcFn harness.CodexRPCFunc, fetchCounter *atomic.Int32) cliDeps {
	t.Helper()
	base := t.TempDir()
	paths := store.Paths{
		ConfigDir: filepath.Join(base, "cfg"),
		StateDir:  filepath.Join(base, "state"),
	}
	return cliDeps{
		paths: paths,
		now:   func() time.Time { return now },
		registryFactory: func(p store.Paths, inflight *store.InflightStore, cfg *config.Config) *harness.Registry {
			codex := harness.NewCodexAdapter(p, inflight)
			codex.Now = func() time.Time { return now }
			codex.SessionsDir = filepath.Join(base, "missing-sessions")
			codex.SpawnRefresh = func(string) error { return nil }
			codex.RPCCall = func(ctx context.Context, method string, params any) (json.RawMessage, error) {
				if fetchCounter != nil && method == "account/rateLimits/read" {
					fetchCounter.Add(1)
				}
				return rpcFn(ctx, method, params)
			}
			if cfg != nil {
				codex.ExtraModels = cfg.ExtraModelsFor(harness.CodexHarnessID)
			}
			return harness.NewRegistry(codex)
		},
	}
}

func TestCLISetupCodexTextJSONAndErrors(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	reset5h := now.Add(4 * time.Hour).Unix()
	reset7d := now.Add(120 * time.Hour).Unix()

	okRPC := func(_ context.Context, method string, _ any) (json.RawMessage, error) {
		switch method {
		case "account/rateLimits/read":
			return json.RawMessage(`{
				"rateLimits": {
					"primary":   {"usedPercent": 8.0, "windowDurationMins": 300,   "resetsAt": ` + jsonInt(reset5h) + `},
					"secondary": {"usedPercent": 19.5, "windowDurationMins": 10080, "resetsAt": ` + jsonInt(reset7d) + `}
				}
			}`), nil
		case "model/list":
			return json.RawMessage(`{
				"data": [
					{
						"id": "gpt-6.3-astra",
						"model": "gpt-6.3-astra",
						"displayName": "GPT-6.3 Astra",
						"hidden": false,
						"supportedReasoningEfforts": [{"reasoningEffort": "low"}, {"reasoningEffort": "high"}]
					},
					{
						"id": "gpt-6-luna",
						"model": "gpt-6-luna",
						"displayName": "GPT-6 Luna",
						"hidden": false,
						"supportedReasoningEfforts": [{"reasoningEffort": "low"}]
					}
				],
				"nextCursor": ""
			}`), nil
		default:
			return nil, errors.New("unexpected rpc method: " + method)
		}
	}

	var fetches atomic.Int32
	deps := newTestCodexCLIDeps(t, now, okRPC, &fetches)

	// 1. CLI help documents `setup ... codex`.
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"help"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || !strings.Contains(stdout.String(), "codex") {
		t.Fatalf("help should mention codex; code=%d out=%s", code, stdout.String())
	}

	// 2. `model-buddy setup codex --json` verifies live quota & model discovery.
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"setup", "codex", "--json"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK {
		t.Fatalf("setup codex --json exit=%d stderr=%s", code, stderr.String())
	}
	var payload struct {
		Harness    string                 `json:"harness"`
		OK         bool                   `json:"ok"`
		ModelCount int                    `json:"model_count"`
		Pools      []harness.PoolMeta     `json:"pools"`
		Snapshots  []harness.PoolSnapshot `json:"snapshots"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal setup codex --json: %v (raw=%s)", err, stdout.String())
	}
	if !payload.OK || payload.Harness != harness.CodexHarnessID || payload.ModelCount != 2 {
		t.Fatalf("unexpected setup codex JSON payload: %+v", payload)
	}
	if len(payload.Pools) != 1 || payload.Pools[0].ID != harness.CodexPoolID {
		t.Fatalf("unexpected pools: %+v", payload.Pools)
	}
	if len(payload.Snapshots) != 1 || payload.Snapshots[0].Source != harness.CodexSourceAppServer || payload.Snapshots[0].WeeklyUsedPct != 19.5 {
		t.Fatalf("unexpected snapshots: %+v", payload.Snapshots)
	}

	// 3. Human-readable `model-buddy setup codex`.
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"setup", "codex"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || !strings.Contains(stdout.String(), "Verified Codex CLI: discovered 2 models across 1 quota pools.") {
		t.Fatalf("setup codex text exit=%d out=%q stderr=%s", code, stdout.String(), stderr.String())
	}

	// 4. `_refresh --harness codex` updates usage cache via live RPC.
	before := fetches.Load()
	stderr.Reset()
	code = runCLI([]string{"_refresh", "--harness", "codex"}, strings.NewReader(""), &stdout, &stderr, deps)
	if code != exitOK || fetches.Load() != before+1 {
		t.Fatalf("_refresh --harness codex exit=%d fetches=%d (before=%d) stderr=%s", code, fetches.Load(), before, stderr.String())
	}

	// 5. Failure path: live quota RPC fails -> exitRuntime with error JSON.
	failDeps := newTestCodexCLIDeps(t, now, func(_ context.Context, _ string, _ any) (json.RawMessage, error) {
		return nil, errors.New("codex not authenticated")
	}, nil)
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"setup", "codex", "--json"}, strings.NewReader(""), &stdout, &stderr, failDeps)
	if code != exitRuntime {
		t.Fatalf("setup codex failure exit=%d, want %d (stderr=%s)", code, exitRuntime, stderr.String())
	}
	if !strings.Contains(stdout.String(), "verify codex usage") {
		t.Fatalf("expected error JSON on stdout, got %q", stdout.String())
	}
}

func jsonInt(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
