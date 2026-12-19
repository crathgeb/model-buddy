package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCLIMCPSubcommandStdioAndInvalidConfig(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	deps := newTestCLIDeps(t, now, sampleAgyUsage, nil)

	// 1. Invalid config.yaml exits 2 and writes ZERO bytes to stdout.
	badCfg := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(badCfg, []byte("schema_version: 99\n"), 0600); err != nil {
		t.Fatalf("write bad config: %v", err)
	}
	var badOut, badErr bytes.Buffer
	code := runCLI([]string{"mcp", "--config", badCfg}, strings.NewReader(""), &badOut, &badErr, deps)
	if code != exitUsage {
		t.Fatalf("mcp bad config exit=%d, want %d (stderr=%s)", code, exitUsage, badErr.String())
	}
	if badOut.Len() != 0 {
		t.Fatalf("mcp bad config wrote non-empty stdout: %q", badOut.String())
	}

	// 2. Valid stdio JSON-RPC initialize + list_lanes through `runCLI("mcp")`.
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var stderr bytes.Buffer

	done := make(chan int, 1)
	go func() {
		defer outW.Close()
		done <- runCLI([]string{"mcp"}, inR, outW, &stderr, deps)
	}()

	reader := bufio.NewReader(outR)
	send := func(line string) {
		t.Helper()
		if _, err := io.WriteString(inW, line+"\n"); err != nil {
			t.Fatalf("write stdin: %v", err)
		}
	}
	readJSON := func() map[string]any {
		t.Helper()
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read stdout: %v (stderr=%s)", err, stderr.String())
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &m); err != nil {
			t.Fatalf("stdout emitted non-JSON: %q (%v)", line, err)
		}
		if m["jsonrpc"] != "2.0" {
			t.Fatalf("missing jsonrpc 2.0: %v", m)
		}
		return m
	}

	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"cli-test","version":"1.0"}}}`)
	initResp := readJSON()
	if initResp["error"] != nil {
		t.Fatalf("initialize error: %v", initResp["error"])
	}
	send(`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`)

	send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_lanes","arguments":{}}}`)
	lanesResp := readJSON()
	if lanesResp["error"] != nil {
		t.Fatalf("list_lanes error: %v", lanesResp["error"])
	}

	_ = inW.Close()
	if exitCode := <-done; exitCode != exitOK {
		t.Fatalf("mcp clean shutdown exit=%d, want 0 (stderr=%s)", exitCode, stderr.String())
	}
}
