package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
)

func TestParseAndCompareVersions(t *testing.T) {
	good := map[string]Version{"1.2.3": {1, 2, 3}, "v0.1.1": {0, 1, 1}, " v10.0.20 ": {10, 0, 20}}
	for in, want := range good {
		got, ok := ParseVersion(in)
		if !ok || got != want {
			t.Errorf("ParseVersion(%q) = %v,%v want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "dev", "1.2", "1.2.3.4", "1.2.x", "01.2.3", "1.2.3-rc1", "-1.2.3", "1..3", "v", "1.2.3+b"} {
		if _, ok := ParseVersion(bad); ok {
			t.Errorf("ParseVersion(%q) unexpectedly ok", bad)
		}
	}
	if !NewerVersion("0.2.0", "0.1.9") || NewerVersion("0.1.9", "0.2.0") || NewerVersion("1.0.0", "1.0.0") {
		t.Error("NewerVersion ordering wrong")
	}
	if !NewerVersion("v0.0.1", "dev") {
		t.Error("any release should be newer than dev")
	}
	if NewerVersion("garbage", "0.1.0") || NewerVersion("garbage", "dev") {
		t.Error("invalid candidate must never be newer")
	}
	if !VersionBefore("0.9.0", "0.10.0") || VersionBefore("0.10.0", "0.9.0") || VersionBefore("dev", "1.0.0") || VersionBefore("1.0.0", "dev") {
		t.Error("VersionBefore wrong")
	}
	if NormalizeVersion("v1.2.3") != "1.2.3" || NormalizeVersion("x") != "" {
		t.Error("NormalizeVersion wrong")
	}
}

func makeArchive(t *testing.T, files map[string]string, symlinkBinary bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if symlinkBinary {
		if err := tw.WriteHeader(&tar.Header{Name: "model-buddy", Typeflag: tar.TypeSymlink, Linkname: "/bin/sh"}); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func sha(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestExtractBinary(t *testing.T) {
	got, err := ExtractBinary(makeArchive(t, map[string]string{"README.md": "hi", "model-buddy": "BIN"}, false))
	if err != nil || string(got) != "BIN" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := ExtractBinary(makeArchive(t, map[string]string{"README.md": "hi"}, false)); err == nil {
		t.Error("expected error for missing binary")
	}
	if _, err := ExtractBinary(makeArchive(t, nil, true)); err == nil {
		t.Error("symlink must not count as regular file")
	}
	if _, err := ExtractBinary([]byte("not gzip")); err == nil {
		t.Error("expected gzip error")
	}
}

func TestChecksumFor(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	txt := []byte(sum + "  a.tar.gz\n" + sum + " *b.tar.gz\nbogus line\n")
	if got, err := ChecksumFor(txt, "a.tar.gz"); err != nil || got != sum {
		t.Errorf("a: %q %v", got, err)
	}
	if _, err := ChecksumFor(txt, "b.tar.gz"); err != nil {
		t.Errorf("binary-mode marker should parse: %v", err)
	}
	if _, err := ChecksumFor(txt, "c.tar.gz"); err == nil {
		t.Error("missing entry must fail")
	}
	if _, err := ChecksumFor([]byte("abc  x\n"), "x"); err == nil {
		t.Error("short digest must fail")
	}
}

func TestLatestRedirect(t *testing.T) {
	var method atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method.Store(r.Method)
		switch r.URL.Path {
		case "/latest":
			http.Redirect(w, r, "/releases/tag/v1.4.2", http.StatusFound)
		default:
			t.Errorf("redirect must not be followed, got %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	s := &ReleaseSource{LatestURL: srv.URL + "/latest"}
	rel, err := s.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "1.4.2" || rel.URL != srv.URL+"/releases/tag/v1.4.2" {
		t.Errorf("got %+v", rel)
	}
	if method.Load() != http.MethodHead {
		t.Errorf("method = %v, want HEAD", method.Load())
	}
}

func TestLatestJSONFallbackAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json":
			if r.Method == http.MethodGet {
				fmt.Fprint(w, `{"tag_name":"v2.0.1","html_url":"https://example.test/releases/tag/v2.0.1"}`)
			}
		case "/badjson":
			if r.Method == http.MethodGet {
				fmt.Fprint(w, `{`)
			}
		case "/badtag":
			http.Redirect(w, r, "/releases/tag/nightly", http.StatusFound)
		case "/noloc":
			w.WriteHeader(http.StatusFound)
		case "/boom":
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	rel, err := (&ReleaseSource{LatestURL: srv.URL + "/json"}).Latest(ctx)
	if err != nil || rel.Version != "2.0.1" || rel.URL != "https://example.test/releases/tag/v2.0.1" {
		t.Fatalf("json fallback: %+v %v", rel, err)
	}
	for _, p := range []string{"/badjson", "/badtag", "/noloc", "/boom"} {
		_, err := (&ReleaseSource{LatestURL: srv.URL + p}).Latest(ctx)
		if !errors.Is(err, ErrReleaseUnavailable) {
			t.Errorf("%s: want ErrReleaseUnavailable, got %v", p, err)
		}
	}
	srv.Close()
	if _, err := (&ReleaseSource{LatestURL: srv.URL + "/json"}).Latest(ctx); !errors.Is(err, ErrReleaseUnavailable) {
		t.Errorf("network failure: %v", err)
	}
}

func releaseServer(t *testing.T, version, goos, goarch string, archive []byte, checksum string) *httptest.Server {
	t.Helper()
	name := ArchiveName(version, goos, goarch)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v" + version + "/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n", checksum, name)
		case "/v" + version + "/" + name:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestDownloadVerifiesChecksum(t *testing.T) {
	arch := makeArchive(t, map[string]string{"model-buddy": "BINARY", "README.md": "r"}, false)
	srv := releaseServer(t, "1.0.0", "linux", "arm64", arch, sha(arch))
	defer srv.Close()
	s := &ReleaseSource{DownloadBaseURL: srv.URL, GOOS: "linux", GOARCH: "arm64"}
	got, err := s.Download(context.Background(), "v1.0.0")
	if err != nil || string(got) != "BINARY" {
		t.Fatalf("got %q, %v", got, err)
	}

	bad := releaseServer(t, "1.0.0", "linux", "arm64", arch, strings.Repeat("0", 64))
	defer bad.Close()
	_, err = (&ReleaseSource{DownloadBaseURL: bad.URL, GOOS: "linux", GOARCH: "arm64"}).Download(context.Background(), "1.0.0")
	if !errors.Is(err, ErrReleaseUnavailable) || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("mismatch: %v", err)
	}

	// Missing platform entry / asset.
	_, err = (&ReleaseSource{DownloadBaseURL: srv.URL, GOOS: "darwin", GOARCH: "amd64"}).Download(context.Background(), "1.0.0")
	if !errors.Is(err, ErrReleaseUnavailable) {
		t.Errorf("missing entry: %v", err)
	}
	if _, err := s.Download(context.Background(), "nope"); !errors.Is(err, ErrReleaseUnavailable) {
		t.Errorf("bad version: %v", err)
	}

	// Valid checksum but archive lacks the binary.
	noBin := makeArchive(t, map[string]string{"README.md": "x"}, false)
	nb := releaseServer(t, "1.0.0", "linux", "arm64", noBin, sha(noBin))
	defer nb.Close()
	_, err = (&ReleaseSource{DownloadBaseURL: nb.URL, GOOS: "linux", GOARCH: "arm64"}).Download(context.Background(), "1.0.0")
	if !errors.Is(err, ErrReleaseUnavailable) {
		t.Errorf("no binary: %v", err)
	}
}

type fakeSource struct {
	latest    Release
	latestErr error
	bin       []byte
	dlErr     error
	latestN   atomic.Int32
	dlN       atomic.Int32
}

func (f *fakeSource) Latest(context.Context) (Release, error) {
	f.latestN.Add(1)
	return f.latest, f.latestErr
}
func (f *fakeSource) Download(context.Context, string) ([]byte, error) {
	f.dlN.Add(1)
	return f.bin, f.dlErr
}

func TestCheckerCacheTTL(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	src := &fakeSource{latest: Release{Version: "0.3.0", URL: "https://x/tag/v0.3.0"}}
	paths := store.Paths{StateDir: t.TempDir()}
	c := &Checker{Source: src, CachePath: paths.UpdateCheckFile(), Current: "0.2.0", Now: func() time.Time { return now }}

	res, err := c.Check(context.Background(), false)
	if err != nil || res.Cached || !res.UpdateAvailable || res.LatestVersion != "0.3.0" {
		t.Fatalf("first: %+v %v", res, err)
	}
	if filepath.Base(c.CachePath) != "update-check.json" {
		t.Error("cache filename")
	}

	now = now.Add(5*time.Hour + 59*time.Minute)
	res, err = c.Check(context.Background(), false)
	if err != nil || !res.Cached || src.latestN.Load() != 1 {
		t.Fatalf("within ttl: %+v %v calls=%d", res, err, src.latestN.Load())
	}

	// Cached entry is re-evaluated against the current version.
	c.Current = "0.3.0"
	res, _ = c.Check(context.Background(), false)
	if res.UpdateAvailable {
		t.Error("should be up to date once current catches up")
	}

	now = now.Add(2 * time.Minute) // past 6h
	src.latest = Release{Version: "0.4.0"}
	res, err = c.Check(context.Background(), false)
	if err != nil || res.Cached || res.LatestVersion != "0.4.0" || src.latestN.Load() != 2 {
		t.Fatalf("expired: %+v %v", res, err)
	}

	// force bypasses a fresh cache.
	if res, _ = c.Check(context.Background(), true); res.Cached || src.latestN.Load() != 3 {
		t.Errorf("force: %+v calls=%d", res, src.latestN.Load())
	}

	// Failed live lookup surfaces the error even with a stale cache.
	now = now.Add(24 * time.Hour)
	src.latestErr = ErrReleaseUnavailable
	if _, err := c.Check(context.Background(), false); !errors.Is(err, ErrReleaseUnavailable) {
		t.Errorf("want error, got %v", err)
	}

	// Corrupt cache is ignored.
	if err := os.WriteFile(c.CachePath, []byte("{garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	src.latestErr = nil
	if res, err = c.Check(context.Background(), false); err != nil || res.Cached {
		t.Errorf("corrupt cache: %+v %v", res, err)
	}
}

func TestCheckerWithoutCachePath(t *testing.T) {
	src := &fakeSource{latest: Release{Version: "1.0.0"}}
	c := &Checker{Source: src, Current: "dev"}
	for i := 0; i < 2; i++ {
		res, err := c.Check(context.Background(), false)
		if err != nil || res.Cached || !res.UpdateAvailable {
			t.Fatalf("%+v %v", res, err)
		}
	}
	if src.latestN.Load() != 2 {
		t.Error("no cache path means no caching")
	}
}

func TestIsHomebrewPath(t *testing.T) {
	if !IsHomebrewPath("/opt/homebrew/Cellar/model-buddy/0.1.1/bin/model-buddy") {
		t.Error("cellar path should match")
	}
	if IsHomebrewPath("/usr/local/bin/model-buddy") || IsHomebrewPath("/opt/homebrew/Cellar/other/1/bin/x") {
		t.Error("non-cellar path matched")
	}
}

// fakeBinary writes a shell script that mimics "model-buddy version --json".
func fakeBinary(t *testing.T, path, version string) {
	t.Helper()
	script := fmt.Sprintf("#!/bin/sh\necho '{\"version\":\"%s\"}'\n", version)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func skipNoUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX shell")
	}
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

func TestInstallDirectAtomicReplace(t *testing.T) {
	skipNoUnix(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "model-buddy")
	fakeBinary(t, exe, "0.1.0")
	newBin := []byte("#!/bin/sh\necho '{\"version\":\"0.2.0\"}'\n")
	src := &fakeSource{bin: newBin}

	res, err := Install(context.Background(), InstallOptions{Executable: exe, Target: "v0.2.0", Source: src})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || res.Method != MethodDirect || res.Version != "0.2.0" || res.Unlock == nil {
		t.Fatalf("result %+v", res)
	}
	got, _ := os.ReadFile(exe)
	if !bytes.Equal(got, newBin) {
		t.Error("binary not replaced")
	}
	if st, _ := os.Stat(exe); st.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", st.Mode())
	}
	if names := listDir(t, dir); len(names) != 1 {
		t.Errorf("temp files left behind: %v", names)
	}
}

func TestInstallFollowsSymlink(t *testing.T) {
	skipNoUnix(t)
	dir := t.TempDir()
	realDir := filepath.Join(dir, "real")
	_ = os.Mkdir(realDir, 0o755)
	real := filepath.Join(realDir, "model-buddy")
	fakeBinary(t, real, "0.1.0")
	link := filepath.Join(dir, "model-buddy")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	src := &fakeSource{bin: []byte("#!/bin/sh\necho '{\"version\":\"0.2.0\"}'\n")}
	res, err := Install(context.Background(), InstallOptions{Executable: link, Target: "0.2.0", Source: src})
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(real)
	if res.Path != want {
		t.Errorf("path %q want %q", res.Path, want)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("symlink was replaced instead of its target")
	}
	if v, _ := RunBinaryVersion(context.Background(), real); v != "0.2.0" {
		t.Errorf("target version %q", v)
	}
}

func TestInstallSelfCheckFailureRollsBack(t *testing.T) {
	skipNoUnix(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "model-buddy")
	fakeBinary(t, exe, "0.1.0")
	orig, _ := os.ReadFile(exe)

	cases := map[string][]byte{
		"wrong version": []byte("#!/bin/sh\necho '{\"version\":\"9.9.9\"}'\n"),
		"crashing":      []byte("#!/bin/sh\nexit 3\n"),
		"not json":      []byte("#!/bin/sh\necho hello\n"),
	}
	for name, bin := range cases {
		_, err := Install(context.Background(), InstallOptions{Executable: exe, Target: "0.2.0", Source: &fakeSource{bin: bin}})
		if !errors.Is(err, ErrSelfCheck) {
			t.Errorf("%s: want ErrSelfCheck, got %v", name, err)
		}
		if got, _ := os.ReadFile(exe); !bytes.Equal(got, orig) {
			t.Errorf("%s: live binary modified", name)
		}
		if names := listDir(t, dir); len(names) != 1 {
			t.Errorf("%s: temp file left behind %v", name, names)
		}
	}
	// Lock must be released after failure.
	unlock, err := LockDir(context.Background(), dir, time.Millisecond)
	if err != nil {
		t.Fatalf("lock leaked: %v", err)
	}
	_ = unlock()
}

func TestInstallDownloadErrorLeavesBinary(t *testing.T) {
	skipNoUnix(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "model-buddy")
	fakeBinary(t, exe, "0.1.0")
	_, err := Install(context.Background(), InstallOptions{Executable: exe, Target: "0.2.0", Source: &fakeSource{dlErr: fmt.Errorf("%w: boom", ErrReleaseUnavailable)}})
	if !errors.Is(err, ErrReleaseUnavailable) {
		t.Fatalf("got %v", err)
	}
	if v, _ := RunBinaryVersion(context.Background(), exe); v != "0.1.0" {
		t.Errorf("binary changed: %s", v)
	}
}

func TestInstallDowngradeAndNoop(t *testing.T) {
	skipNoUnix(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "model-buddy")
	fakeBinary(t, exe, "0.5.0")
	src := &fakeSource{bin: []byte("x")}

	_, err := Install(context.Background(), InstallOptions{Executable: exe, Target: "0.4.0", Source: src})
	if !errors.Is(err, ErrWouldDowngrade) {
		t.Fatalf("want ErrWouldDowngrade, got %v", err)
	}
	res, err := Install(context.Background(), InstallOptions{Executable: exe, Target: "0.5.0", Source: src})
	if err != nil || res.Changed {
		t.Fatalf("noop: %+v %v", res, err)
	}
	if src.dlN.Load() != 0 {
		t.Error("must not download when downgrade/no-op")
	}
}

func TestInstallInvalidInputs(t *testing.T) {
	ctx := context.Background()
	if _, err := Install(ctx, InstallOptions{Executable: "/x", Target: "dev", Source: &fakeSource{}}); err == nil {
		t.Error("invalid target")
	}
	if _, err := Install(ctx, InstallOptions{Target: "1.0.0", Source: &fakeSource{}}); err == nil {
		t.Error("missing exe")
	}
	if _, err := Install(ctx, InstallOptions{Executable: filepath.Join(t.TempDir(), "nope"), Target: "1.0.0", Source: &fakeSource{}}); err == nil {
		t.Error("nonexistent exe")
	}
}

func TestDirectoryLockSerializesInstalls(t *testing.T) {
	skipNoUnix(t)
	dir := t.TempDir()
	unlock, err := LockDir(context.Background(), dir, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := LockDir(ctx, dir, 5*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second lock should time out, got %v", err)
	}

	exe := filepath.Join(dir, "model-buddy")
	fakeBinary(t, exe, "0.1.0")
	ctx2, cancel2 := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel2()
	_, err = Install(ctx2, InstallOptions{Executable: exe, Target: "0.2.0", Source: &fakeSource{bin: []byte("x")}, LockPoll: 5 * time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("install under held lock: %v", err)
	}
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	u2, err := LockDir(context.Background(), dir, time.Millisecond)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	_ = u2()
}

func TestInstallKeepLock(t *testing.T) {
	skipNoUnix(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "model-buddy")
	fakeBinary(t, exe, "0.1.0")
	src := &fakeSource{bin: []byte("#!/bin/sh\necho '{\"version\":\"0.2.0\"}'\n")}
	res, err := Install(context.Background(), InstallOptions{Executable: exe, Target: "0.2.0", Source: src, KeepLock: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := LockDir(ctx, dir, 5*time.Millisecond); err == nil {
		t.Fatal("lock should still be held")
	}
	if err := res.Unlock(); err != nil {
		t.Fatal(err)
	}
	u, err := LockDir(context.Background(), dir, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	_ = u()
}

func brewFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	cellar := filepath.Join(root, "Cellar", "model-buddy", "0.1.0", "bin")
	if err := os.MkdirAll(cellar, 0o755); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(cellar, "model-buddy")
	fakeBinary(t, real, "0.1.0")
	bin := filepath.Join(root, "bin")
	_ = os.Mkdir(bin, 0o755)
	link := filepath.Join(bin, "model-buddy")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	return link, real
}

type brewCall struct {
	env  []string
	args string
}

func TestInstallHomebrew(t *testing.T) {
	skipNoUnix(t)
	link, real := brewFixture(t)
	var calls []brewCall
	runner := func(infoStable string, upgradeTo string) CommandRunner {
		return func(_ context.Context, env []string, name string, args ...string) ([]byte, error) {
			calls = append(calls, brewCall{env, name + " " + strings.Join(args, " ")})
			switch strings.Join(args, " ") {
			case "info --json=v2 model-buddy":
				return []byte(fmt.Sprintf(`{"formulae":[{"versions":{"stable":"%s"}}]}`, infoStable)), nil
			case "upgrade model-buddy":
				if upgradeTo != "" {
					fakeBinary(t, real, upgradeTo)
				}
			}
			return nil, nil
		}
	}

	res, err := Install(context.Background(), InstallOptions{Executable: link, Target: "0.2.0", RunCommand: runner("0.2.0", "0.2.0")})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || res.Method != MethodHomebrew || res.Path != link {
		t.Fatalf("result %+v", res)
	}
	want := []string{"brew update", "brew info --json=v2 model-buddy", "brew upgrade model-buddy"}
	if len(calls) != 3 {
		t.Fatalf("calls %+v", calls)
	}
	for i, w := range want {
		if calls[i].args != w {
			t.Errorf("call %d = %q want %q", i, calls[i].args, w)
		}
	}
	if len(calls[1].env) != 1 || calls[1].env[0] != "HOMEBREW_NO_AUTO_UPDATE=1" || len(calls[2].env) != 1 {
		t.Errorf("info/upgrade must set HOMEBREW_NO_AUTO_UPDATE=1: %+v", calls)
	}

	// Formula lags behind target.
	fakeBinary(t, real, "0.1.0")
	calls = nil
	_, err = Install(context.Background(), InstallOptions{Executable: link, Target: "0.2.0", RunCommand: runner("0.1.5", "")})
	if err == nil || !strings.Contains(err.Error(), "formula") {
		t.Errorf("stale formula: %v", err)
	}
	for _, c := range calls {
		if strings.Contains(c.args, "upgrade") {
			t.Error("must not upgrade when formula version mismatches")
		}
	}

	// Upgrade that doesn't yield the target fails verification.
	_, err = Install(context.Background(), InstallOptions{Executable: link, Target: "0.2.0", RunCommand: runner("0.2.0", "0.1.9")})
	if !errors.Is(err, ErrSelfCheck) {
		t.Errorf("post-upgrade check: %v", err)
	}

	// brew failure surfaces.
	failing := func(context.Context, []string, string, ...string) ([]byte, error) { return nil, errors.New("no brew") }
	if _, err := Install(context.Background(), InstallOptions{Executable: link, Target: "0.2.0", RunCommand: failing}); err == nil {
		t.Error("brew failure should error")
	}

	// Already at target is a no-op; newer is a downgrade.
	fakeBinary(t, real, "0.2.0")
	calls = nil
	res, err = Install(context.Background(), InstallOptions{Executable: link, Target: "0.2.0", RunCommand: runner("0.2.0", "")})
	if err != nil || res.Changed || len(calls) != 0 {
		t.Errorf("noop: %+v %v calls=%v", res, err, calls)
	}
	if _, err := Install(context.Background(), InstallOptions{Executable: link, Target: "0.1.0", RunCommand: runner("0.1.0", "")}); !errors.Is(err, ErrWouldDowngrade) {
		t.Errorf("downgrade: %v", err)
	}
}

func TestInstallConcurrentOnlyOneWins(t *testing.T) {
	skipNoUnix(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "model-buddy")
	fakeBinary(t, exe, "0.1.0")
	src := &fakeSource{bin: []byte("#!/bin/sh\necho '{\"version\":\"0.2.0\"}'\n")}
	var changed atomic.Int32
	done := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() {
			res, err := Install(context.Background(), InstallOptions{Executable: exe, Target: "0.2.0", Source: src, LockPoll: time.Millisecond})
			if err == nil && res.Changed {
				changed.Add(1)
			}
			done <- err
		}()
	}
	for i := 0; i < 4; i++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if changed.Load() != 1 || src.dlN.Load() != 1 {
		t.Errorf("changed=%d downloads=%d, want 1/1", changed.Load(), src.dlN.Load())
	}
}
