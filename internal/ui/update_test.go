package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
	"github.com/crathgeb/model-buddy/internal/update"
)

type fakeRelease struct {
	latest  update.Release
	latErr  error
	bin     []byte
	dlErr   error
	latestN atomic.Int32
	dlN     atomic.Int32
}

func (f *fakeRelease) Latest(context.Context) (update.Release, error) {
	f.latestN.Add(1)
	return f.latest, f.latErr
}

func (f *fakeRelease) Download(context.Context, string) ([]byte, error) {
	f.dlN.Add(1)
	return f.bin, f.dlErr
}

func scriptFor(v string) []byte {
	return []byte(fmt.Sprintf("#!/bin/sh\necho '{\"version\":\"%s\"}'\n", v))
}

type updEnv struct {
	srv      *Server
	src      *fakeRelease
	exe      string
	paths    store.Paths
	restarts chan restartCall
	now      time.Time
	nowMu    sync.Mutex
}

type restartCall struct {
	exe    string
	unlock func() error
}

func newUpdEnv(t *testing.T, running string, withRestart bool) *updEnv {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX shell")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "bin", "model-buddy")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, scriptFor(running), 0o755); err != nil {
		t.Fatal(err)
	}
	e := &updEnv{
		src:      &fakeRelease{latest: update.Release{Version: "0.2.0", URL: "https://example.test/releases/tag/v0.2.0"}, bin: scriptFor("0.2.0")},
		exe:      exe,
		paths:    store.Paths{ConfigDir: filepath.Join(dir, "cfg"), StateDir: filepath.Join(dir, "state")},
		restarts: make(chan restartCall, 4),
		now:      time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC),
	}
	opts := Options{
		Host:          DefaultHost,
		Port:          DefaultPort,
		Paths:         e.paths,
		ConfigPath:    e.paths.ConfigFile(),
		Version:       running,
		Commit:        "abc1234",
		BuildDate:     "2026-12-01",
		Executable:    exe,
		ReleaseSource: e.src,
		Now:           func() time.Time { e.nowMu.Lock(); defer e.nowMu.Unlock(); return e.now },
	}
	if withRestart {
		opts.Restart = func(exe string, unlock func() error) { e.restarts <- restartCall{exe, unlock} }
	}
	srv, err := NewServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	e.srv = srv
	return e
}

func (e *updEnv) advance(d time.Duration) {
	e.nowMu.Lock()
	e.now = e.now.Add(d)
	e.nowMu.Unlock()
}

func (e *updEnv) do(method, path, body, remote string, hdr map[string]string) *httptest.ResponseRecorder {
	var rdr *bytes.Reader
	if body != "" {
		rdr = bytes.NewReader([]byte(body))
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rdr)
	if remote != "" {
		req.RemoteAddr = remote
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	return rec
}

const loopbackPeer = "127.0.0.1:54321"

func (e *updEnv) post(body string) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, "/api/update", body, loopbackPeer, nil)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func diskVer(t *testing.T, exe string) string {
	t.Helper()
	v, err := update.RunBinaryVersion(context.Background(), exe)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestGetVersion(t *testing.T) {
	e := newUpdEnv(t, "0.1.1", false)
	rec := e.do(http.MethodGet, "/api/version", "", loopbackPeer, nil)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("code=%d cc=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	got := decode[VersionResponse](t, rec)
	if got != (VersionResponse{Version: "0.1.1", Commit: "abc1234", BuildDate: "2026-12-01", InstalledVersion: "0.1.1"}) {
		t.Errorf("%+v", got)
	}
}

func TestGetVersionDefaultsToDev(t *testing.T) {
	srv, err := NewServer(Options{Paths: store.Paths{ConfigDir: t.TempDir(), StateDir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	if got := decode[VersionResponse](t, rec); got.Version != "dev" {
		t.Errorf("%+v", got)
	}
}

func TestGetUpdateCachedAndRefresh(t *testing.T) {
	e := newUpdEnv(t, "0.1.1", false)
	get := func(q string) update.CheckResult {
		rec := e.do(http.MethodGet, "/api/update"+q, "", loopbackPeer, nil)
		if rec.Code != 200 {
			t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
		}
		return decode[update.CheckResult](t, rec)
	}
	r1 := get("")
	if r1.Cached || !r1.UpdateAvailable || r1.CurrentVersion != "0.1.1" || r1.LatestVersion != "0.2.0" || r1.ReleaseURL == "" {
		t.Fatalf("first: %+v", r1)
	}
	if _, err := os.Stat(e.paths.UpdateCheckFile()); err != nil {
		t.Errorf("cache file not written: %v", err)
	}
	e.advance(time.Hour)
	if r2 := get(""); !r2.Cached || e.src.latestN.Load() != 1 {
		t.Fatalf("second should be cached: %+v calls=%d", r2, e.src.latestN.Load())
	}
	e.src.latest.Version = "0.3.0"
	if r3 := get("?refresh=1"); r3.Cached || r3.LatestVersion != "0.3.0" || e.src.latestN.Load() != 2 {
		t.Fatalf("refresh: %+v", r3)
	}
	e.advance(7 * time.Hour)
	e.src.latest.Version = "0.4.0"
	if r4 := get(""); r4.Cached || r4.LatestVersion != "0.4.0" {
		t.Fatalf("expired: %+v", r4)
	}
}

func TestGetUpdateUpToDateAndFailure(t *testing.T) {
	e := newUpdEnv(t, "0.2.0", false)
	rec := e.do(http.MethodGet, "/api/update", "", loopbackPeer, nil)
	if got := decode[update.CheckResult](t, rec); got.UpdateAvailable {
		t.Errorf("up to date reported as available: %+v", got)
	}

	e = newUpdEnv(t, "0.1.1", false)
	e.src.latErr = fmt.Errorf("%w: offline", update.ErrReleaseUnavailable)
	rec = e.do(http.MethodGet, "/api/update", "", loopbackPeer, nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("code=%d", rec.Code)
	}
	if m := decode[map[string]string](t, rec); !strings.Contains(m["error"], "offline") {
		t.Errorf("%v", m)
	}
}

func TestPostUpdateRequiresLoopbackPeer(t *testing.T) {
	e := newUpdEnv(t, "0.1.1", true)
	for _, peer := range []string{"192.0.2.10:1234", "10.0.0.5:80", "[2001:db8::1]:80", "garbage"} {
		rec := e.do(http.MethodPost, "/api/update", `{"version":"0.2.0"}`, peer, nil)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: code=%d", peer, rec.Code)
		}
	}
	if e.src.dlN.Load() != 0 || diskVer(t, e.exe) != "0.1.1" {
		t.Error("forbidden request must not install")
	}
	for _, peer := range []string{"127.0.0.1:1", "[::1]:1"} {
		e2 := newUpdEnv(t, "0.1.1", true)
		if rec := e2.do(http.MethodPost, "/api/update", `{"version":"0.2.0"}`, peer, nil); rec.Code != http.StatusAccepted {
			t.Errorf("%s: code=%d body=%s", peer, rec.Code, rec.Body.String())
		}
	}
}

func TestPostUpdateOriginGuard(t *testing.T) {
	e := newUpdEnv(t, "0.1.1", true)
	rec := e.do(http.MethodPost, "/api/update", `{"version":"0.2.0"}`, loopbackPeer, map[string]string{"Origin": "http://evil.example"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("code=%d", rec.Code)
	}
	if diskVer(t, e.exe) != "0.1.1" {
		t.Error("cross-origin request installed")
	}
}

func TestPostUpdateStrictJSON(t *testing.T) {
	e := newUpdEnv(t, "0.1.1", true)
	bad := []string{
		``, `{`, `[]`, `"0.2.0"`,
		`{"version":"0.2.0","extra":1}`,
		`{"version":"0.2.0"} {"version":"0.2.0"}`,
		`{"version":"0.2.0"}garbage`,
		`{"version":"latest"}`, `{"version":""}`, `{}`, `{"version":"1.2"}`,
	}
	for _, body := range bad {
		if rec := e.post(body); rec.Code != http.StatusBadRequest {
			t.Errorf("%q: code=%d want 400", body, rec.Code)
		}
	}
	if e.src.dlN.Load() != 0 {
		t.Error("bad request downloaded")
	}
}

func TestPostUpdateUpToDate(t *testing.T) {
	e := newUpdEnv(t, "0.2.0", true)
	for _, v := range []string{"0.2.0", "v0.2.0"} {
		rec := e.post(fmt.Sprintf(`{"version":%q}`, v))
		if rec.Code != 200 {
			t.Fatalf("code=%d", rec.Code)
		}
		if got := decode[UpdateResponse](t, rec); got != (UpdateResponse{Status: "up_to_date", Version: "0.2.0"}) {
			t.Errorf("%+v", got)
		}
	}
	if len(e.restarts) != 0 || e.src.dlN.Load() != 0 {
		t.Error("no restart/download expected")
	}
}

func TestPostUpdateDowngradeConflict(t *testing.T) {
	e := newUpdEnv(t, "0.3.0", true)
	if rec := e.post(`{"version":"0.2.0"}`); rec.Code != http.StatusConflict {
		t.Fatalf("code=%d", rec.Code)
	}
	// On-disk binary newer than the running one (e.g. updated by the CLI).
	e = newUpdEnv(t, "0.1.0", true)
	if err := os.WriteFile(e.exe, scriptFor("0.9.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if rec := e.post(`{"version":"0.2.0"}`); rec.Code != http.StatusConflict {
		t.Fatalf("disk newer: code=%d", rec.Code)
	}
	if len(e.restarts) != 0 {
		t.Error("restart on conflict")
	}
}

func TestPostUpdateSuccessRestartsWithLockHeld(t *testing.T) {
	e := newUpdEnv(t, "0.1.1", true)
	rec := e.post(`{"version":"0.2.0"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := decode[UpdateResponse](t, rec); got != (UpdateResponse{Status: "restarting", Version: "0.2.0"}) {
		t.Errorf("%+v", got)
	}
	if !rec.Flushed {
		t.Error("response must be flushed before restart")
	}
	select {
	case rc := <-e.restarts:
		want, _ := filepath.EvalSymlinks(e.exe)
		if rc.exe != want {
			t.Errorf("restart exe %q want %q", rc.exe, want)
		}
		// Lock stays held until the restart owner unlocks.
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
		defer cancel()
		if _, err := update.LockDir(ctx, filepath.Dir(want), 5*time.Millisecond); err == nil {
			t.Error("install lock should be held during restart")
		}
		if err := rc.unlock(); err != nil {
			t.Fatal(err)
		}
		u, err := update.LockDir(context.Background(), filepath.Dir(want), time.Millisecond)
		if err != nil {
			t.Fatalf("lock after unlock: %v", err)
		}
		_ = u()
	default:
		t.Fatal("Restart callback not invoked")
	}
	if diskVer(t, e.exe) != "0.2.0" {
		t.Error("binary not updated")
	}
	// Second install attempt is blocked while the restart is pending.
	if rec := e.post(`{"version":"0.3.0"}`); rec.Code != http.StatusConflict {
		t.Errorf("second update during restart: code=%d", rec.Code)
	}
}

func TestPostUpdateWithoutRestartCallbackReleasesLock(t *testing.T) {
	e := newUpdEnv(t, "0.1.1", false)
	rec := e.post(`{"version":"0.2.0"}`)
	if rec.Code != 200 || decode[UpdateResponse](t, rec).Status != "installed" {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	u, err := update.LockDir(context.Background(), filepath.Dir(e.exe), time.Millisecond)
	if err != nil {
		t.Fatalf("lock leaked: %v", err)
	}
	_ = u()
}

func TestPostUpdateReleaseErrors(t *testing.T) {
	e := newUpdEnv(t, "0.1.1", true)
	e.src.dlErr = fmt.Errorf("%w: checksum mismatch", update.ErrReleaseUnavailable)
	rec := e.post(`{"version":"0.2.0"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("code=%d", rec.Code)
	}
	if diskVer(t, e.exe) != "0.1.1" || len(e.restarts) != 0 {
		t.Error("failed download must not change anything")
	}
	// busy flag must be reset so a retry works.
	e.src.dlErr = nil
	if rec := e.post(`{"version":"0.2.0"}`); rec.Code != http.StatusAccepted {
		t.Errorf("retry code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestPostUpdateInstallError(t *testing.T) {
	e := newUpdEnv(t, "0.1.1", true)
	e.src.bin = scriptFor("9.9.9") // fails self-check
	rec := e.post(`{"version":"0.2.0"}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if diskVer(t, e.exe) != "0.1.1" || len(e.restarts) != 0 {
		t.Error("failed install must leave binary untouched")
	}

	// Executable missing -> install error, not a panic.
	e2 := newUpdEnv(t, "0.1.1", true)
	_ = os.Remove(e2.exe)
	if rec := e2.post(`{"version":"0.2.0"}`); rec.Code != http.StatusInternalServerError {
		t.Errorf("missing exe: code=%d", rec.Code)
	}
}

func TestPostUpdateConcurrentInstallConflict(t *testing.T) {
	e := newUpdEnv(t, "0.1.1", true)
	block := make(chan struct{})
	started := make(chan struct{})
	e.srv.upd.source = &blockingSource{inner: e.src, started: started, block: block}

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- e.post(`{"version":"0.2.0"}`) }()
	<-started
	if rec := e.post(`{"version":"0.2.0"}`); rec.Code != http.StatusConflict {
		t.Errorf("concurrent: code=%d", rec.Code)
	}
	close(block)
	if rec := <-done; rec.Code != http.StatusAccepted {
		t.Errorf("first: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if rc := <-e.restarts; rc.unlock != nil {
		_ = rc.unlock()
	}
}

type blockingSource struct {
	inner   *fakeRelease
	started chan struct{}
	block   chan struct{}
	once    sync.Once
}

func (b *blockingSource) Latest(ctx context.Context) (update.Release, error) {
	return b.inner.Latest(ctx)
}

func (b *blockingSource) Download(ctx context.Context, v string) ([]byte, error) {
	b.once.Do(func() { close(b.started) })
	select {
	case <-b.block:
	case <-ctx.Done():
		return nil, errors.New("canceled")
	}
	return b.inner.Download(ctx, v)
}

func TestIsLoopbackPeer(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:80": true, "127.9.9.9:1": true, "[::1]:9": true,
		"192.0.2.1:1": false, "[fe80::1]:1": false, "localhost:80": false, "nonsense": false, "": false,
	}
	for addr, want := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = addr
		if got := isLoopbackPeer(r); got != want {
			t.Errorf("%q: got %v want %v", addr, got, want)
		}
	}
}

func TestAssetsExposeUpdateUI(t *testing.T) {
	html, err := embeddedAssets.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}
	js, _ := embeddedAssets.ReadFile("assets/app.js")
	for _, want := range []string{"sidebarVersion", "updateCard"} {
		if !bytes.Contains(html, []byte(want)) {
			t.Errorf("index.html missing %s", want)
		}
	}
	for _, want := range []string{"/api/update", "/api/version", "Update & Restart", "Waiting for restart"} {
		if !bytes.Contains(js, []byte(want)) {
			t.Errorf("app.js missing %q", want)
		}
	}
	if bytes.Contains(js, []byte("location.reload()")) && !bytes.Contains(js, []byte("updateReloadBtn")) {
		t.Error("reload must only happen on explicit click")
	}
}
