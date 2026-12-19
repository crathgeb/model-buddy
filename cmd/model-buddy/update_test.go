package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
	"github.com/crathgeb/model-buddy/internal/update"
)

type fakeUpdateSource struct {
	latest  update.Release
	err     error
	bin     []byte
	latestN atomic.Int32
	dlN     atomic.Int32
}

func (f *fakeUpdateSource) Latest(context.Context) (update.Release, error) {
	f.latestN.Add(1)
	return f.latest, f.err
}

func (f *fakeUpdateSource) Download(context.Context, string) ([]byte, error) {
	f.dlN.Add(1)
	return f.bin, nil
}

func versionScript(v string) []byte {
	return []byte(fmt.Sprintf("#!/bin/sh\necho '{\"version\":\"%s\"}'\n", v))
}

type updateEnv struct {
	deps cliDeps
	exe  string
	src  *fakeUpdateSource
}

func newUpdateEnv(t *testing.T, running, latest string) *updateEnv {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX shell")
	}
	old := version
	version = running
	t.Cleanup(func() { version = old })

	dir := t.TempDir()
	exe := filepath.Join(dir, "bin", "model-buddy")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, versionScript(running), 0o755); err != nil {
		t.Fatal(err)
	}
	src := &fakeUpdateSource{
		latest: update.Release{Version: latest, URL: "https://example.test/releases/tag/v" + latest},
		bin:    versionScript(latest),
	}
	return &updateEnv{
		exe: exe,
		src: src,
		deps: cliDeps{
			paths:         store.Paths{ConfigDir: filepath.Join(dir, "cfg"), StateDir: filepath.Join(dir, "state")},
			now:           func() time.Time { return time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC) },
			releaseSource: src,
			executable:    func() (string, error) { return exe, nil },
		},
	}
}

func (e *updateEnv) run(stdin string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := runCLI(append([]string{"update"}, args...), strings.NewReader(stdin), &out, &errb, e.deps)
	return code, out.String(), errb.String()
}

func (e *updateEnv) diskVersion(t *testing.T) string {
	t.Helper()
	v, err := update.RunBinaryVersion(context.Background(), e.exe)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestUpdateCheckText(t *testing.T) {
	e := newUpdateEnv(t, "0.1.1", "0.2.0")
	code, out, _ := e.run("", "--check")
	if code != exitOK || !strings.Contains(out, "Update available: v0.1.1 -> v0.2.0") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if e.diskVersion(t) != "0.1.1" {
		t.Error("--check must not install")
	}
	if _, err := os.Stat(e.deps.paths.UpdateCheckFile()); err != nil {
		t.Errorf("check should write cache: %v", err)
	}

	e = newUpdateEnv(t, "0.2.0", "0.2.0")
	code, out, _ = e.run("", "--check")
	if code != exitOK || !strings.Contains(out, "up to date") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestUpdateCheckJSON(t *testing.T) {
	e := newUpdateEnv(t, "0.1.1", "0.2.0")
	code, out, _ := e.run("", "--check", "--json")
	if code != exitOK {
		t.Fatalf("code=%d", code)
	}
	var got updateCheckOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	if got.CurrentVersion != "0.1.1" || got.LatestVersion != "0.2.0" || !got.UpdateAvailable || got.ReleaseURL == "" {
		t.Errorf("%+v", got)
	}
}

func TestUpdateCheckNetworkError(t *testing.T) {
	e := newUpdateEnv(t, "0.1.1", "0.2.0")
	e.src.err = fmt.Errorf("%w: offline", update.ErrReleaseUnavailable)
	code, _, errOut := e.run("", "--check")
	if code != exitRuntime || !strings.Contains(errOut, "offline") {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	code, out, _ := e.run("", "--check", "--json")
	if code != exitRuntime || !strings.Contains(out, `"error"`) {
		t.Fatalf("json error: code=%d out=%q", code, out)
	}
}

func TestUpdateYesInstalls(t *testing.T) {
	for _, flagName := range []string{"--yes", "-y"} {
		e := newUpdateEnv(t, "0.1.1", "0.2.0")
		code, out, errOut := e.run("", flagName)
		if code != exitOK {
			t.Fatalf("%s: code=%d err=%q", flagName, code, errOut)
		}
		if !strings.Contains(out, "Updated model-buddy v0.1.1 -> v0.2.0") || !strings.Contains(out, "plugin") {
			t.Errorf("%s: out=%q", flagName, out)
		}
		if strings.Contains(out, "[y/N]") {
			t.Errorf("--yes must not prompt")
		}
		if e.diskVersion(t) != "0.2.0" {
			t.Errorf("%s: not installed", flagName)
		}
	}
}

func TestUpdatePrompt(t *testing.T) {
	e := newUpdateEnv(t, "0.1.1", "0.2.0")
	code, out, _ := e.run("n\n")
	if code != exitOK || !strings.Contains(out, "Update model-buddy v0.1.1 -> v0.2.0? [y/N]: ") || !strings.Contains(out, "Aborted") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if e.diskVersion(t) != "0.1.1" || e.src.dlN.Load() != 0 {
		t.Error("declined prompt must not install")
	}
	if code, _, _ = e.run(""); code != exitOK || e.diskVersion(t) != "0.1.1" {
		t.Error("EOF on stdin must default to No")
	}
	code, out, _ = e.run("Y\n")
	if code != exitOK || e.diskVersion(t) != "0.2.0" {
		t.Fatalf("accepted prompt: code=%d out=%q", code, out)
	}
}

func TestUpdateAlreadyUpToDate(t *testing.T) {
	e := newUpdateEnv(t, "0.2.0", "0.2.0")
	code, out, _ := e.run("", "--yes")
	if code != exitOK || !strings.Contains(out, "already up to date") || e.src.dlN.Load() != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	code, out, _ = e.run("", "--yes", "--json")
	var got updateResultOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Status != "up_to_date" || code != exitOK {
		t.Fatalf("json: %v %q", err, out)
	}
	// Latest older than current is also "up to date", never a downgrade.
	e = newUpdateEnv(t, "0.3.0", "0.2.0")
	if code, _, _ = e.run("", "--yes"); code != exitOK || e.diskVersion(t) != "0.3.0" {
		t.Error("must not downgrade to older latest")
	}
}

func TestUpdateSpecificVersion(t *testing.T) {
	e := newUpdateEnv(t, "0.1.1", "0.9.9")
	e.src.bin = versionScript("0.3.0")
	code, out, errOut := e.run("", "--version", "v0.3.0", "--yes", "--json")
	if code != exitOK {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	var got updateResultOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "updated" || got.Version != "0.3.0" || got.PreviousVersion != "0.1.1" || got.Method != "direct" {
		t.Errorf("%+v", got)
	}
	if e.src.latestN.Load() != 0 {
		t.Error("--version must not query latest")
	}
	if e.diskVersion(t) != "0.3.0" {
		t.Error("not installed")
	}
}

func TestUpdateDowngradeRejected(t *testing.T) {
	e := newUpdateEnv(t, "0.3.0", "0.3.0")
	code, _, errOut := e.run("", "--version", "0.2.0", "--yes")
	if code != exitUsage || !strings.Contains(errOut, "downgrade") {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	if e.diskVersion(t) != "0.3.0" || e.src.dlN.Load() != 0 {
		t.Error("downgrade must not touch the binary")
	}

	// On-disk binary newer than the running build is also refused (exit 2).
	e = newUpdateEnv(t, "0.1.0", "0.2.0")
	if err := os.WriteFile(e.exe, versionScript("0.5.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, errOut = e.run("", "--yes")
	if code != exitUsage || !strings.Contains(errOut, "downgrade") {
		t.Fatalf("on-disk newer: code=%d err=%q", code, errOut)
	}
}

func TestUpdateFlagValidation(t *testing.T) {
	cases := map[string][]string{
		"check+version":     {"--check", "--version", "0.2.0"},
		"json alone":        {"--json"},
		"bad version":       {"--version", "banana", "--yes"},
		"partial version":   {"--version", "1.2", "--yes"},
		"unexpected arg":    {"extra"},
		"unknown flag":      {"--nope"},
		"json+version only": {"--json", "--version", "0.2.0"},
	}
	for name, args := range cases {
		e := newUpdateEnv(t, "0.1.1", "0.2.0")
		code, _, _ := e.run("", args...)
		if code != exitUsage {
			t.Errorf("%s: code=%d want %d", name, code, exitUsage)
		}
		if e.src.latestN.Load() != 0 || e.src.dlN.Load() != 0 {
			t.Errorf("%s: network touched on invalid flags", name)
		}
	}
}

func TestUpdateJSONNeverBlocksOnStdin(t *testing.T) {
	e := newUpdateEnv(t, "0.1.1", "0.2.0")
	e.deps.releaseSource = e.src
	// A reader that fails the test if read.
	var out, errb bytes.Buffer
	code := runCLI([]string{"update", "--json"}, failReader{t}, &out, &errb, e.deps)
	if code != exitUsage {
		t.Fatalf("code=%d", code)
	}
}

type failReader struct{ t *testing.T }

func (f failReader) Read([]byte) (int, error) {
	f.t.Error("stdin must not be read")
	return 0, errors.New("unexpected read")
}

func TestUpdateFromDevBuild(t *testing.T) {
	e := newUpdateEnv(t, "dev", "0.2.0")
	if err := os.WriteFile(e.exe, versionScript("dev"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := e.run("", "--yes")
	if code != exitOK || e.diskVersion(t) != "0.2.0" {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestUpdateInstallFailureExitCode(t *testing.T) {
	e := newUpdateEnv(t, "0.1.1", "0.2.0")
	e.src.bin = versionScript("9.9.9") // fails candidate self-check
	code, _, errOut := e.run("", "--yes")
	if code != exitRuntime || !strings.Contains(errOut, "self-check") {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	if e.diskVersion(t) != "0.1.1" {
		t.Error("binary must be untouched on failed self-check")
	}
}

func TestUsageMentionsUpdate(t *testing.T) {
	var b bytes.Buffer
	printUsage(&b)
	if !strings.Contains(b.String(), "model-buddy update") {
		t.Error("usage must document update")
	}
}

// panicSource fails the test if any network lookup is attempted.
type panicSource struct{ t *testing.T }

func (p panicSource) Latest(context.Context) (update.Release, error) {
	p.t.Error("offline command attempted an update lookup")
	return update.Release{}, errors.New("offline")
}
func (p panicSource) Download(context.Context, string) ([]byte, error) {
	p.t.Error("offline command attempted a download")
	return nil, errors.New("offline")
}

func TestOfflineCommandsNeverCheckForUpdates(t *testing.T) {
	deps := newTestCLIDeps(t, time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC), "{}", nil)
	deps.releaseSource = panicSource{t}
	for _, args := range [][]string{
		{"pick", "--prompt", "hello", "--json"},
		{"status", "--json"},
		{"release", "nonexistent-id", "--json"},
		{"record", "--harness", "claude-code", "--pool", "x", "--json"},
		{"version", "--json"},
	} {
		var out, errb bytes.Buffer
		runCLI(args, strings.NewReader(""), &out, &errb, deps)
	}
	if _, err := os.Stat(deps.paths.UpdateCheckFile()); err == nil {
		t.Error("offline commands must not write update-check.json")
	}
}

func TestPerformRestart(t *testing.T) {
	var gotExe string
	var gotArgs, gotEnv []string
	unlocked := 0
	req := &restartRequest{exe: "/new/model-buddy", unlock: func() error { unlocked++; return nil }}
	deps := cliDeps{execFn: func(exe string, args, env []string) error {
		gotExe, gotArgs, gotEnv = exe, args, env
		return nil
	}}
	var errb bytes.Buffer
	if code := performRestart(req, nil, &errb, deps); code != exitOK {
		t.Fatalf("code=%d", code)
	}
	if gotExe != "/new/model-buddy" || len(gotArgs) == 0 || gotArgs[0] != "/new/model-buddy" {
		t.Errorf("exec args: %s %v", gotExe, gotArgs)
	}
	found := false
	for _, kv := range gotEnv {
		if kv == restartedEnv+"=1" {
			found = true
		}
	}
	if !found {
		t.Error("restart env marker missing")
	}
	if unlocked != 0 {
		t.Error("lock must stay held across a successful exec (closed by exec)")
	}

	// exec failure releases the lock.
	deps.execFn = func(string, []string, []string) error { return errors.New("exec boom") }
	if code := performRestart(req, nil, &errb, deps); code != exitRuntime || unlocked != 1 {
		t.Errorf("exec failure: code=%d unlocked=%d", code, unlocked)
	}
	// shutdown failure releases the lock and never execs.
	called := false
	deps.execFn = func(string, []string, []string) error { called = true; return nil }
	if code := performRestart(req, errors.New("serve failed"), &errb, deps); code != exitRuntime || unlocked != 2 || called {
		t.Errorf("shutdown failure: code=%d unlocked=%d called=%v", code, unlocked, called)
	}
}
