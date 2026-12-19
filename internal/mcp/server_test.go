package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/engine"
	"github.com/crathgeb/model-buddy/internal/harness"
	"github.com/crathgeb/model-buddy/internal/store"
)

type jsonRPCFrame struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

type callToolRPCResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}

type listToolsRPCResult struct {
	Tools []struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		InputSchema map[string]any `json:"inputSchema"`
	} `json:"tools"`
}

const goldenMCPAgyUsage = `{
  "status": "SUCCESS",
  "command": {
    "name": "usage",
    "data": {
      "groups": [
        {
          "name": "Gemini Models",
          "description": "Models within this group: Gemini Neon, Gemini Carbon, Gemini Hydrogen",
          "buckets": [
            { "id": "gemini-weekly", "window": "weekly", "remaining_fraction": 0.75, "reset_time": "2026-12-22T00:00:00Z" },
            { "id": "gemini-5h",     "window": "5h",     "remaining_fraction": 0.90, "reset_time": "2026-12-19T00:00:00Z" }
          ]
        },
        {
          "name": "Claude and GPT models",
          "description": "Models within this group: Claude Opus 5.5, Claude Sonnet 5.5",
          "buckets": [
            { "id": "3p-weekly", "window": "weekly", "remaining_fraction": 1.0 },
            { "id": "3p-5h",     "window": "5h",     "remaining_fraction": 1.0 }
          ]
        }
      ]
    }
  }
}`

func TestStdioMCPGoldenJSONRPCFlow(t *testing.T) {
	base := t.TempDir()
	paths := store.Paths{
		ConfigDir: filepath.Join(base, "cfg"),
		StateDir:  filepath.Join(base, "state"),
	}
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)

	cfg := config.Default()
	if err := config.Save(paths.ConfigFile(), cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}

	// Seed Claude as hot (80% used, 3.5d left) so non-critical hard task spills to antigravity
	// while critical=true overrides reserve and picks claude-code opus.
	reset := now.Add(84 * time.Hour)
	if err := harness.SaveUsageCache(paths, harness.UsageCache{
		HarnessID: harness.ClaudeHarnessID,
		FetchedAt: now.Add(-1 * time.Minute),
		Pools: []harness.PoolSnapshot{{
			HarnessID:     harness.ClaudeHarnessID,
			PoolID:        harness.ClaudePoolID,
			PoolLabel:     harness.ClaudePoolLabel,
			WeeklyUsedPct: 80.0,
			WeeklyResetAt: &reset,
			Burst5hPct:    12.0,
			FetchedAt:     now.Add(-1 * time.Minute),
			Source:        harness.ClaudeSourceShim,
		}},
	}); err != nil {
		t.Fatalf("seed claude usage: %v", err)
	}

	// Seed cached Antigravity models so RawModelIDs are used for cli_flags/command.
	if err := harness.SaveModelCatalog(paths, harness.AgyHarnessID, now, []harness.ModelSpec{
		{
			ID:          "gemini-4-neon",
			Label:       "Gemini Neon",
			PoolID:      harness.AgyGeminiPoolID,
			Efforts:     []string{"high"},
			RawModelIDs: map[string]string{"high": "gemini-4-neon-high"},
		},
		{
			ID:          "gemini-4-carbon",
			Label:       "Gemini Carbon",
			PoolID:      harness.AgyGeminiPoolID,
			Efforts:     []string{"medium"},
			RawModelIDs: map[string]string{"medium": "gemini-4-carbon-medium"},
		},
		{
			ID:          "gemini-4-hydrogen",
			Label:       "Gemini Hydrogen",
			PoolID:      harness.AgyGeminiPoolID,
			Efforts:     []string{"low"},
			RawModelIDs: map[string]string{"low": "gemini-4-hydrogen-low"},
		},
		{
			ID:          "claude-opus-5-5",
			Label:       "Claude Opus 5.5",
			PoolID:      harness.AgyClaudePoolID,
			Efforts:     []string{"high"},
			RawModelIDs: map[string]string{"high": "claude-opus-5-5-high"},
		},
		{
			ID:          "claude-sonnet-5-5",
			Label:       "Claude Sonnet 5.5",
			PoolID:      harness.AgyClaudePoolID,
			Efforts:     []string{"medium"},
			RawModelIDs: map[string]string{"medium": "claude-sonnet-5-5-medium"},
		},
	}, nil); err != nil {
		t.Fatalf("seed agy models: %v", err)
	}

	var agyExecCalls atomic.Int32
	var stderr bytes.Buffer

	srv := NewServer(Options{
		ConfigPath: paths.ConfigFile(),
		Paths:      paths,
		Stderr:     &stderr,
		Now:        func() time.Time { return now },
		RegistryFactory: func(p store.Paths, inflight *store.InflightStore, c *config.Config) *harness.Registry {
			cc := harness.NewClaudeCodeAdapter(p, inflight)
			cc.Now = func() time.Time { return now }
			cc.ClaudeSettingsPath = filepath.Join(base, "no-claude-settings.json")

			agy := harness.NewAntigravityAdapter(p, inflight)
			agy.Now = func() time.Time { return now }
			agy.SpawnRefresh = func(string) error { return nil }
			agy.ExecCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
				agyExecCalls.Add(1)
				if len(args) > 0 && args[0] == "models" {
					return []byte("gemini-4-neon-high Gemini Neon (High)\ngemini-4-carbon-medium Gemini Carbon (Medium)\ngemini-4-hydrogen-low Gemini Hydrogen (Low)\nclaude-opus-5-5-high Claude Opus 5.5 (High)\nclaude-sonnet-5-5-medium Claude Sonnet 5.5 (Medium)\n"), nil
				}
				return []byte(goldenMCPAgyUsage), nil
			}
			return harness.NewRegistry(cc, agy)
		},
	})

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var rawStdout bytes.Buffer

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		defer outW.Close()
		errCh <- srv.Serve(ctx, inR, io.MultiWriter(outW, &rawStdout))
	}()

	reader := bufio.NewReader(outR)
	send := func(frame string) {
		t.Helper()
		if _, err := io.WriteString(inW, frame+"\n"); err != nil {
			t.Fatalf("write stdin frame: %v", err)
		}
	}
	recv := func(wantID string) jsonRPCFrame {
		t.Helper()
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("read stdout frame for id=%s: %v (stderr=%s)", wantID, err, stderr.String())
			}
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			var f jsonRPCFrame
			if err := json.Unmarshal([]byte(trimmed), &f); err != nil {
				t.Fatalf("stdout emitted non-JSON-RPC line: %v\nraw=%q", err, trimmed)
			}
			if f.JSONRPC != "2.0" {
				t.Fatalf("stdout frame missing jsonrpc 2.0: %q", trimmed)
			}
			// Ignore server-initiated notifications if any; match response ID.
			if string(f.ID) == wantID {
				return f
			}
		}
	}

	// 1. initialize + notifications/initialized.
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test-client","version":"1.0.0"}}}`)
	initFrame := recv("1")
	if len(initFrame.Error) > 0 {
		t.Fatalf("initialize failed: %s", string(initFrame.Error))
	}
	var initRes struct {
		ServerInfo struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
		Capabilities struct {
			Tools map[string]any `json:"tools"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(initFrame.Result, &initRes); err != nil {
		t.Fatalf("unmarshal initialize result: %v", err)
	}
	if initRes.ServerInfo.Name != ServerName {
		t.Errorf("serverInfo.name = %q, want %q", initRes.ServerInfo.Name, ServerName)
	}
	send(`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`)

	// 2. tools/list.
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	listFrame := recv("2")
	if len(listFrame.Error) > 0 {
		t.Fatalf("tools/list failed: %s", string(listFrame.Error))
	}
	var listRes listToolsRPCResult
	if err := json.Unmarshal(listFrame.Result, &listRes); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	if len(listRes.Tools) != 3 {
		t.Fatalf("expected 3 tools, got %d: %+v", len(listRes.Tools), listRes.Tools)
	}
	toolByName := map[string]map[string]any{}
	for _, tool := range listRes.Tools {
		toolByName[tool.Name] = tool.InputSchema
	}
	for _, wantName := range []string{"recommend_model", "quota_status", "list_lanes"} {
		if _, exists := toolByName[wantName]; !exists {
			t.Fatalf("tools/list missing tool %q", wantName)
		}
	}
	recProps, _ := toolByName["recommend_model"]["properties"].(map[string]any)
	for _, wantProp := range []string{"prompt", "lane", "tags", "critical", "reserve"} {
		if _, exists := recProps[wantProp]; !exists {
			t.Errorf("recommend_model schema missing property %q", wantProp)
		}
	}

	// 3. tools/call recommend_model (default reserve=true, critical=false -> spills to antigravity & reserves).
	send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"recommend_model","arguments":{"prompt":"Debug race condition in OAuth token refresh"}}}`)
	rec1 := decodeToolCallResult(t, recv("3"))
	if rec1.IsError {
		t.Fatalf("recommend_model #3 returned isError: %+v", rec1)
	}
	var pick1 engine.PickResult
	if err := json.Unmarshal([]byte(rec1.Content[0].Text), &pick1); err != nil {
		t.Fatalf("unmarshal PickResult #3: %v", err)
	}
	if pick1.Lane != "hard" || pick1.Harness != "antigravity" || pick1.Model != "gemini-4-neon" || !pick1.Reserved || pick1.ReservationID == "" {
		t.Fatalf("unexpected recommend_model #3 result: %+v", pick1)
	}
	if len(pick1.Command) != 3 || pick1.Command[0] != "agy" || pick1.Command[2] != "gemini-4-neon-high" {
		t.Fatalf("unexpected command in recommend_model #3: %v", pick1.Command)
	}

	// 4. tools/call recommend_model (critical=true, reserve=false -> overrides reserve to claude-code).
	send(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"recommend_model","arguments":{"lane":"hard","critical":true,"reserve":false}}}`)
	rec2 := decodeToolCallResult(t, recv("4"))
	if rec2.IsError {
		t.Fatalf("recommend_model #4 returned isError: %+v", rec2)
	}
	var pick2 engine.PickResult
	if err := json.Unmarshal([]byte(rec2.Content[0].Text), &pick2); err != nil {
		t.Fatalf("unmarshal PickResult #4: %v", err)
	}
	if pick2.Harness != "claude-code" || pick2.Model != "opus" || !pick2.Critical || pick2.Reserved || pick2.ReservationID != "" {
		t.Fatalf("unexpected recommend_model #4 result: %+v", pick2)
	}

	// 5. tools/call quota_status (refresh=false -> sees active in-flight reservation from #3).
	send(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"quota_status","arguments":{}}}`)
	qs1 := decodeToolCallResult(t, recv("5"))
	if qs1.IsError {
		t.Fatalf("quota_status #5 returned isError: %+v", qs1)
	}
	var status1 quotaStatusOutput
	if err := json.Unmarshal([]byte(qs1.Content[0].Text), &status1); err != nil {
		t.Fatalf("unmarshal quota_status #5: %v", err)
	}
	if status1.InflightCount != 1 {
		t.Errorf("quota_status #5 inflight_count = %d, want 1", status1.InflightCount)
	}
	if len(status1.Harnesses) != 2 || len(status1.Pools) != 3 {
		t.Fatalf("quota_status #5 expected 2 enabled harnesses and 3 pools, got harnesses=%d pools=%d", len(status1.Harnesses), len(status1.Pools))
	}

	// 6. tools/call quota_status (refresh=true -> triggers fresh live refresh).
	beforeRefresh := agyExecCalls.Load()
	send(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"quota_status","arguments":{"refresh":true}}}`)
	qs2 := decodeToolCallResult(t, recv("6"))
	if qs2.IsError {
		t.Fatalf("quota_status #6 returned isError: %+v", qs2)
	}
	if after := agyExecCalls.Load(); after <= beforeRefresh {
		t.Errorf("expected refresh=true to invoke agy CLI (before=%d after=%d)", beforeRefresh, after)
	}
	var status2 quotaStatusOutput
	if err := json.Unmarshal([]byte(qs2.Content[0].Text), &status2); err != nil {
		t.Fatalf("unmarshal quota_status #6: %v", err)
	}
	if len(status2.Pools) != 3 {
		t.Errorf("quota_status #6 expected 3 pools, got %d", len(status2.Pools))
	}

	// 7. tools/call list_lanes ({}).
	send(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"list_lanes","arguments":{}}}`)
	ll := decodeToolCallResult(t, recv("7"))
	if ll.IsError {
		t.Fatalf("list_lanes #7 returned isError: %+v", ll)
	}
	var lanesOut listLanesOutput
	if err := json.Unmarshal([]byte(ll.Content[0].Text), &lanesOut); err != nil {
		t.Fatalf("unmarshal list_lanes #7: %v", err)
	}
	if lanesOut.DefaultLane != "everyday" || len(lanesOut.Lanes) != 3 {
		t.Fatalf("unexpected list_lanes output: %+v", lanesOut)
	}
	if len(lanesOut.Lanes[0].Tags) == 0 || len(lanesOut.Lanes[0].Fallbacks) != 3 {
		t.Errorf("unexpected hard lane details: %+v", lanesOut.Lanes[0])
	}

	// 8. tools/call recommend_model with unknown lane -> returns MCP tool error (isError=true).
	send(`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"recommend_model","arguments":{"lane":"nonexistent-lane"}}}`)
	recErr := decodeToolCallResult(t, recv("8"))
	if !recErr.IsError {
		t.Fatalf("expected isError=true for unknown lane, got %+v", recErr)
	}

	// Close stdin to shut down server cleanly.
	_ = inW.Close()
	if err := <-errCh; err != nil {
		t.Fatalf("Serve returned error on clean shutdown: %v (stderr=%s)", err, stderr.String())
	}

	// Final strict audit: verify EVERY single non-empty line ever written to stdout was valid JSON-RPC 2.0.
	scanner := bufio.NewScanner(&rawStdout)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	frameCount := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var f jsonRPCFrame
		if err := json.Unmarshal([]byte(line), &f); err != nil {
			t.Fatalf("raw stdout audit failed: non-JSON line %q: %v", line, err)
		}
		if f.JSONRPC != "2.0" {
			t.Fatalf("raw stdout audit failed: missing jsonrpc 2.0 in %q", line)
		}
		frameCount++
	}
	if frameCount < 8 {
		t.Fatalf("expected at least 8 JSON-RPC response frames on stdout, got %d", frameCount)
	}
}

func TestStdioMCPWithTagsCodexAndCustomHarness(t *testing.T) {
	base := t.TempDir()
	paths := store.Paths{
		ConfigDir: filepath.Join(base, "cfg"),
		StateDir:  filepath.Join(base, "state"),
	}
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)

	cfg := config.Default()
	cfg.Harnesses["claude-code"] = config.HarnessConfig{Enabled: false}
	cfg.Harnesses["antigravity"] = config.HarnessConfig{Enabled: false}
	cfg.Harnesses["codex"] = config.HarnessConfig{Enabled: true}
	cfg.Harnesses["my-custom"] = config.HarnessConfig{
		Enabled:     true,
		Type:        "custom",
		DisplayName: "My Custom Harness",
		Binary:      "mycustom",
		UsageCmd:    `printf '{"pools":[{"pool_id":"my-custom-main","pool_label":"Custom Pool","weekly_used_pct":15.0,"weekly_reset_at":"2026-12-23T00:00:00Z","burst_5h_pct":5.0}]}'`,
		TimeoutMS:   2000,
	}
	cfg.Lanes = []config.Lane{
		{
			ID:         "custom-lane",
			Name:       "Custom Lane",
			ReserveTTL: "5m",
			Tags:       []string{"custom-tag"},
			Fallbacks: []config.Fallback{
				{Harness: "my-custom", Model: "custom-pro", Effort: "high"},
				{Harness: "codex", Model: "gpt-5.3-codex", Effort: "high"},
			},
		},
	}
	cfg.DefaultLane = "custom-lane"
	if err := config.Save(paths.ConfigFile(), cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}

	var stderr bytes.Buffer
	srv := NewServer(Options{
		ConfigPath: paths.ConfigFile(),
		Paths:      paths,
		Stderr:     &stderr,
		Now:        func() time.Time { return now },
		RegistryFactory: func(p store.Paths, inflight *store.InflightStore, c *config.Config) *harness.Registry {
			reg := harness.RegistryForConfig(p, inflight, c)
			// Point Codex sessions dir to empty temp dir so test does not read host ~/.codex.
			if codex, ok := reg.Get(harness.CodexHarnessID); ok {
				if ca, ok := codex.(*harness.CodexAdapter); ok {
					ca.SessionsDir = filepath.Join(base, "empty-codex-sessions")
					ca.Now = func() time.Time { return now }
				}
			}
			return reg
		},
	})

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		defer outW.Close()
		errCh <- srv.Serve(ctx, inR, outW)
	}()

	reader := bufio.NewReader(outR)
	send := func(frame string) {
		t.Helper()
		if _, err := io.WriteString(inW, frame+"\n"); err != nil {
			t.Fatalf("write stdin: %v", err)
		}
	}
	recv := func(wantID string) jsonRPCFrame {
		t.Helper()
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("read stdout: %v (stderr=%s)", err, stderr.String())
			}
			var f jsonRPCFrame
			if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &f); err != nil {
				t.Fatalf("non-JSON-RPC line on stdout: %q", line)
			}
			if string(f.ID) == wantID {
				return f
			}
		}
	}

	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`)
	_ = recv("1")
	send(`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`)

	send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"recommend_model","arguments":{"prompt":"run job","tags":["custom-tag"],"reserve":false}}}`)
	rec := decodeToolCallResult(t, recv("2"))
	if rec.IsError {
		t.Fatalf("recommend_model error: %+v", rec)
	}
	var pick engine.PickResult
	if err := json.Unmarshal([]byte(rec.Content[0].Text), &pick); err != nil {
		t.Fatalf("unmarshal PickResult: %v", err)
	}
	if pick.Harness != "my-custom" || pick.Model != "custom-pro" || len(pick.Command) == 0 || pick.Command[0] != "mycustom" {
		t.Fatalf("unexpected custom harness pick: %+v", pick)
	}

	send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"quota_status","arguments":{}}}`)
	qs := decodeToolCallResult(t, recv("3"))
	if qs.IsError {
		t.Fatalf("quota_status error: %+v", qs)
	}
	var st quotaStatusOutput
	if err := json.Unmarshal([]byte(qs.Content[0].Text), &st); err != nil {
		t.Fatalf("unmarshal quota_status: %v", err)
	}
	if len(st.Harnesses) != 2 || len(st.Pools) != 2 {
		t.Fatalf("expected 2 enabled harnesses (codex + my-custom) and 2 pools, got harnesses=%d pools=%d", len(st.Harnesses), len(st.Pools))
	}

	_ = inW.Close()
	if err := <-errCh; err != nil {
		t.Fatalf("Serve error: %v", err)
	}
}

func decodeToolCallResult(t *testing.T, frame jsonRPCFrame) callToolRPCResult {
	t.Helper()
	if len(frame.Error) > 0 {
		t.Fatalf("unexpected JSON-RPC protocol error: %s", string(frame.Error))
	}
	var res callToolRPCResult
	if err := json.Unmarshal(frame.Result, &res); err != nil {
		t.Fatalf("unmarshal callToolRPCResult: %v (raw=%s)", err, string(frame.Result))
	}
	if len(res.Content) == 0 {
		t.Fatalf("expected non-empty content in tool call result")
	}
	return res
}

func TestStdioMCPRecommendModelSystemOneAndDegradation(t *testing.T) {
	base := t.TempDir()
	paths := store.Paths{
		ConfigDir: filepath.Join(base, "cfg"),
		StateDir:  filepath.Join(base, "state"),
	}
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)

	mockSysOne := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"selected":"hard","confidence":0.95,"matched_tags":["architecture"]}`))
	}))
	defer mockSysOne.Close()

	cfg := config.Default()
	cfg.Classifier.Mode = "system_one"
	cfg.Classifier.SystemOne = config.SystemOneConfig{
		ActiveModel: "kev",
		Endpoint:    mockSysOne.URL + "/v1/systemone",
		TimeoutMS:   500,
	}
	if err := config.Save(paths.ConfigFile(), cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}

	var stderr bytes.Buffer
	srv := NewServer(Options{
		ConfigPath: paths.ConfigFile(),
		Paths:      paths,
		Stderr:     &stderr,
		Now:        func() time.Time { return now },
		RegistryFactory: func(p store.Paths, inflight *store.InflightStore, c *config.Config) *harness.Registry {
			cc := harness.NewClaudeCodeAdapter(p, inflight)
			cc.Now = func() time.Time { return now }
			cc.ClaudeSettingsPath = filepath.Join(base, "missing-claude-settings.json")

			agy := harness.NewAntigravityAdapter(p, inflight)
			agy.Now = func() time.Time { return now }
			agy.SpawnRefresh = func(string) error { return nil }
			agy.ExecCmd = func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if len(args) > 0 && args[0] == "models" {
					return []byte("gemini-4-neon-high Gemini Neon (High)\ngemini-4-carbon-medium Gemini Carbon (Medium)\ngemini-4-hydrogen-low Gemini Hydrogen (Low)\nclaude-opus-5-5-high Claude Opus 5.5 (High)\n"), nil
				}
				return []byte(goldenMCPAgyUsage), nil
			}
			return harness.NewRegistry(cc, agy)
		},
	})

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		defer outW.Close()
		errCh <- srv.Serve(ctx, inR, outW)
	}()

	reader := bufio.NewReader(outR)
	send := func(frame string) {
		t.Helper()
		if _, err := io.WriteString(inW, frame+"\n"); err != nil {
			t.Fatalf("write stdin: %v", err)
		}
	}
	recv := func(wantID string) jsonRPCFrame {
		t.Helper()
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("read stdout: %v (stderr=%s)", err, stderr.String())
			}
			var f jsonRPCFrame
			if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &f); err != nil {
				t.Fatalf("non-JSON-RPC line on stdout: %q", line)
			}
			if string(f.ID) == wantID {
				return f
			}
		}
	}

	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`)
	_ = recv("1")
	send(`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`)

	// 1. Reachable system_one returns classifier="system_one".
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"recommend_model","arguments":{"prompt":"ambiguous architecture work","reserve":false}}}`)
	rec1 := decodeToolCallResult(t, recv("2"))
	if rec1.IsError {
		t.Fatalf("recommend_model #2 error: %+v", rec1)
	}
	var pick1 engine.PickResult
	if err := json.Unmarshal([]byte(rec1.Content[0].Text), &pick1); err != nil {
		t.Fatalf("unmarshal pick1: %v", err)
	}
	if pick1.Classifier != "system_one" || pick1.Lane != "hard" {
		t.Fatalf("expected system_one hard lane, got %+v", pick1)
	}

	// 2. Unreachable system_one degrades cleanly to deterministic Fast Rules.
	mockSysOne.Close()
	send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"recommend_model","arguments":{"prompt":"Fix typo in readme docs","reserve":false}}}`)
	rec2 := decodeToolCallResult(t, recv("3"))
	if rec2.IsError {
		t.Fatalf("recommend_model #3 degraded should not error: %+v", rec2)
	}
	var pick2 engine.PickResult
	if err := json.Unmarshal([]byte(rec2.Content[0].Text), &pick2); err != nil {
		t.Fatalf("unmarshal pick2: %v", err)
	}
	if pick2.Classifier != "deterministic" || pick2.Lane != "quick" || pick2.ClassifierFallbackReason == "" {
		t.Fatalf("expected degraded deterministic quick lane, got %+v", pick2)
	}

	_ = inW.Close()
	if err := <-errCh; err != nil {
		t.Fatalf("Serve error: %v", err)
	}
}
