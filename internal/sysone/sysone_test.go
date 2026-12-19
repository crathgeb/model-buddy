package sysone

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/store"
)

func testPaths(t *testing.T) store.Paths {
	t.Helper()
	base := t.TempDir()
	return store.Paths{
		ConfigDir: filepath.Join(base, "cfg"),
		StateDir:  filepath.Join(base, "state"),
	}
}

func newFastTestManager(t *testing.T) *Manager {
	t.Helper()
	mgr := NewManager(testPaths(t))
	mgr.Now = func() time.Time { return time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC) }
	mgr.HealthTimeout = 150 * time.Millisecond
	mgr.InstallHealthTimeout = 2 * time.Second
	mgr.HealthPollInterval = 15 * time.Millisecond
	return mgr
}

func TestCatalogEntriesHonestMetadata(t *testing.T) {
	entries := Catalog()
	if len(entries) != 3 {
		t.Fatalf("expected 3 catalog entries, got %d", len(entries))
	}

	wantOrder := []string{ModelKev, ModelOpenJev, ModelJevAPI}
	for i, wantID := range wantOrder {
		if entries[i].ID != wantID {
			t.Fatalf("entries[%d].ID = %q, want %q", i, entries[i].ID, wantID)
		}
	}

	want := map[string]struct {
		badge    string
		size     string
		latency  string
		endpoint string
		runtime  string
		hosted   bool
		apiEnv   string
	}{
		ModelKev: {
			badge:    "Recommended",
			size:     "~1.6 GB",
			latency:  "~180ms · $0",
			endpoint: "http://127.0.0.1:8009/v1/systemone",
			runtime:  "jaredpalmer/kev · Local Qwen3.5 (uv / MLX)",
			hosted:   false,
		},
		ModelOpenJev: {
			badge:    "Open weights",
			size:     "~8 GB",
			latency:  "~110ms · $0",
			endpoint: "http://127.0.0.1:8788/v1/systemone",
			runtime:  "ejhshen/OpenJev · CUDA Python (Qwen3.5-4B)",
			hosted:   false,
		},
		ModelJevAPI: {
			badge:    "No download",
			size:     "0 MB",
			latency:  "~150ms · API $",
			endpoint: "https://api.typesafe.ai/v1/systemone",
			runtime:  "TypeSafe AI · Hosted /v1/systemone API",
			hosted:   true,
			apiEnv:   "TYPESAFE_API_KEY",
		},
	}

	for _, e := range entries {
		exp, ok := want[e.ID]
		if !ok {
			t.Fatalf("unexpected catalog ID %q", e.ID)
		}
		if e.Badge != exp.badge || e.Size != exp.size || e.Latency != exp.latency || e.DefaultEndpoint != exp.endpoint || e.Runtime != exp.runtime || e.Hosted != exp.hosted || e.DefaultAPIKeyEnv != exp.apiEnv {
			t.Errorf("catalog[%q] = %+v, want %+v", e.ID, e, exp)
		}
	}

	if _, ok := CatalogByID("laya-onnx"); ok {
		t.Fatal("expected CatalogByID(laya-onnx) to return false")
	}
	if _, ok := CatalogByID("nonexistent"); ok {
		t.Fatal("expected CatalogByID(nonexistent) to return false")
	}
}

func TestSHA256VerificationAndDownload(t *testing.T) {
	payload := []byte("fake-onnx-model-weights-v1")
	validSum := SHA256Hex(payload)
	badSum := SHA256Hex([]byte("corrupted-bytes"))

	if err := VerifySHA256(payload, validSum); err != nil {
		t.Fatalf("VerifySHA256 valid failed: %v", err)
	}
	if err := VerifySHA256(payload, badSum); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	goodDest := filepath.Join(dir, "weights.onnx")
	rec, err := DownloadAndVerify(context.Background(), srv.Client(), srv.URL+"/weights.onnx", validSum, goodDest, store.FilePerm)
	if err != nil {
		t.Fatalf("DownloadAndVerify valid failed: %v", err)
	}
	if rec.SHA256 != validSum || rec.Size != int64(len(payload)) {
		t.Fatalf("unexpected ArtifactRecord: %+v", rec)
	}
	if err := VerifyFileSHA256(goodDest, validSum); err != nil {
		t.Fatalf("VerifyFileSHA256 failed: %v", err)
	}

	badDest := filepath.Join(dir, "corrupt.onnx")
	_, err = DownloadAndVerify(context.Background(), srv.Client(), srv.URL+"/weights.onnx", badSum, badDest, store.FilePerm)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch on corrupt download, got %v", err)
	}
	if _, statErr := os.Stat(badDest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("corrupt artifact must not be written to destination, stat err=%v", statErr)
	}
}

func TestInstallKevLifecycleStartHealthAndRemove(t *testing.T) {
	mgr := newFastTestManager(t)

	// Spin up a real local httptest server pretending to be the Kev HTTP daemon.
	var healthy atomic.Bool
	var sawHealthPath atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			sawHealthPath.Store(true)
		}
		if r.URL.Path == "/v1/models" && healthy.Load() {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"jaredpalmer/kev-0.8b"}]}`))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	mgr.HTTPClient = srv.Client()

	var mu sync.Mutex
	var cmds [][]string
	mgr.LookPath = func(file string) (string, error) {
		if file == "git" || file == "uv" {
			return "/usr/local/bin/" + file, nil
		}
		return "", errors.New("not found")
	}
	mgr.ExecCmd = func(_ context.Context, dir string, _ []string, name string, args ...string) ([]byte, error) {
		mu.Lock()
		cmds = append(cmds, append([]string{name}, args...))
		mu.Unlock()
		if name == "git" && len(args) >= 4 && args[0] == "clone" {
			_ = os.MkdirAll(filepath.Join(args[3], ".git"), store.DirPerm)
		}
		return []byte("ok"), nil
	}

	const fakePID = 424242
	var startedCount atomic.Int32
	var stoppedPID atomic.Int32
	mgr.StartDaemon = func(dir, scriptPath, logPath string, env []string) (DaemonHandle, error) {
		startedCount.Add(1)
		_ = os.WriteFile(logPath, []byte("[kev] Listening on 127.0.0.1:8009\n"), store.FilePerm)
		healthy.Store(true)
		return DaemonHandle{PID: fakePID}, nil
	}
	mgr.ProcessAlive = func(pid int) bool { return pid == fakePID && healthy.Load() }
	mgr.StopProcess = func(pid int) error {
		stoppedPID.Store(int32(pid))
		healthy.Store(false)
		return nil
	}

	endpoint := srv.URL + "/v1/systemone"
	manifest, err := mgr.Install(context.Background(), ModelKev, InstallOptions{Endpoint: endpoint})
	if err != nil {
		t.Fatalf("Install kev failed: %v", err)
	}
	if manifest.ID != ModelKev || manifest.Endpoint != endpoint || manifest.PIDFile == "" || manifest.StartScript == "" {
		t.Fatalf("unexpected kev manifest: %+v", manifest)
	}
	if len(cmds) != 2 || cmds[0][0] != "git" || cmds[0][1] != "clone" || cmds[1][0] != "uv" || cmds[1][1] != "sync" {
		t.Fatalf("unexpected kev install commands: %v", cmds)
	}

	dir := mgr.Paths.SystemOneDir(ModelKev)
	for _, f := range []string{"start.sh", "stop.sh", "server.pid", "manifest.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("expected %s to exist: %v", f, err)
		}
	}
	startBytes, err := os.ReadFile(manifest.StartScript)
	if err != nil {
		t.Fatalf("read kev start.sh: %v", err)
	}
	if !strings.Contains(string(startBytes), "KEV_DTYPE") || !strings.Contains(string(startBytes), "kev.serve") {
		t.Fatalf("unexpected kev start.sh content:\n%s", string(startBytes))
	}

	cfg := config.SystemOneConfig{ActiveModel: ModelKev, Endpoint: endpoint}
	if !mgr.CheckHealth(context.Background(), ModelKev, cfg) {
		t.Fatal("expected kev to report healthy while /v1/models returns 200")
	}
	if sawHealthPath.Load() {
		t.Fatal("kev health probe must use /v1/models and must not request /health")
	}

	// Stop server -> honest health check MUST report false (never lie!).
	healthy.Store(false)
	if mgr.CheckHealth(context.Background(), ModelKev, cfg) {
		t.Fatal("expected kev to report unhealthy when /v1/models is down")
	}

	// EnsureStarted restarts stopped daemon and restores healthy=true.
	if err := mgr.EnsureStarted(context.Background(), ModelKev); err != nil {
		t.Fatalf("EnsureStarted failed: %v", err)
	}
	if startedCount.Load() != 2 {
		t.Fatalf("expected daemon started twice (install + EnsureStarted), got %d", startedCount.Load())
	}
	if !mgr.CheckHealth(context.Background(), ModelKev, cfg) {
		t.Fatal("expected kev healthy after EnsureStarted")
	}

	// Remove stops PID recorded in server.pid and deletes directory.
	wasInstalled, err := mgr.Remove(ModelKev)
	if err != nil || !wasInstalled {
		t.Fatalf("Remove kev = (%v, %v), want (true, nil)", wasInstalled, err)
	}
	if stoppedPID.Load() != fakePID {
		t.Fatalf("expected Remove to stop PID %d, got %d", fakePID, stoppedPID.Load())
	}
	if _, statErr := os.Stat(dir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected dir removed, stat err=%v", statErr)
	}
}

func TestInstallKevMissingUVAndEarlyDaemonExit(t *testing.T) {
	// 1. Missing uv fails clearly and leaves model uninstalled.
	mgrNoUV := newFastTestManager(t)
	mgrNoUV.LookPath = func(file string) (string, error) {
		if file == "git" {
			return "/usr/bin/git", nil
		}
		return "", errors.New("not found")
	}
	if _, err := mgrNoUV.Install(context.Background(), ModelKev, InstallOptions{}); err == nil || !strings.Contains(err.Error(), "uv") {
		t.Fatalf("expected missing uv error, got %v", err)
	}
	if mgrNoUV.IsInstalled(ModelKev) {
		t.Fatal("failed install must not leave model installed")
	}

	// 2. Daemon crashes on startup -> surfaces tail of server.log and cleans up directory.
	mgrCrash := newFastTestManager(t)
	mgrCrash.LookPath = func(file string) (string, error) { return "/usr/bin/" + file, nil }
	mgrCrash.ExecCmd = func(_ context.Context, _ string, _ []string, _ string, _ ...string) ([]byte, error) {
		return []byte("ok"), nil
	}
	mgrCrash.ProbeEndpoint = func(_ context.Context, _ string) bool { return false }
	mgrCrash.StartDaemon = func(dir, scriptPath, logPath string, env []string) (DaemonHandle, error) {
		_ = os.WriteFile(logPath, []byte("line1\nError: ECONNREFUSED huggingface.co\n"), store.FilePerm)
		exited := make(chan error, 1)
		exited <- errors.New("exit status 1")
		close(exited)
		return DaemonHandle{PID: 55555, Exited: exited}, nil
	}
	mgrCrash.StopProcess = func(int) error { return nil }

	_, err := mgrCrash.Install(context.Background(), ModelKev, InstallOptions{})
	if err == nil {
		t.Fatal("expected error on early daemon exit")
	}
	if !strings.Contains(err.Error(), "ECONNREFUSED huggingface.co") {
		t.Fatalf("expected server.log tail in error, got: %v", err)
	}
	if mgrCrash.IsInstalled(ModelKev) {
		t.Fatal("crashed install must not leave manifest on disk")
	}
	if _, statErr := os.Stat(mgrCrash.Paths.SystemOneDir(ModelKev)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("crashed fresh install must clean up dir, stat err=%v", statErr)
	}

	// 3. Default endpoint install uses port 8009.
	mgr := newFastTestManager(t)
	mgr.LookPath = func(file string) (string, error) { return "/usr/bin/" + file, nil }
	mgr.ExecCmd = func(_ context.Context, _ string, _ []string, name string, args ...string) ([]byte, error) {
		if name == "git" && len(args) >= 4 && args[0] == "clone" {
			_ = os.MkdirAll(filepath.Join(args[3], ".git"), store.DirPerm)
		}
		return []byte("ok"), nil
	}
	var ready atomic.Bool
	mgr.ProbeEndpoint = func(_ context.Context, _ string) bool { return ready.Load() }
	mgr.StartDaemon = func(dir, scriptPath, logPath string, env []string) (DaemonHandle, error) {
		ready.Store(true)
		return DaemonHandle{PID: 77777}, nil
	}
	mgr.ProcessAlive = func(int) bool { return true }
	mgr.StopProcess = func(int) error { return nil }

	manifest, err := mgr.Install(context.Background(), ModelKev, InstallOptions{})
	if err != nil {
		t.Fatalf("Install kev default endpoint failed: %v", err)
	}
	if manifest.Endpoint != "http://127.0.0.1:8009/v1/systemone" {
		t.Fatalf("unexpected kev endpoint: %q", manifest.Endpoint)
	}
	startBytes, err := os.ReadFile(manifest.StartScript)
	if err != nil {
		t.Fatalf("read kev start.sh: %v", err)
	}
	if !strings.Contains(string(startBytes), "--port 8009") {
		t.Fatalf("expected --port 8009 in kev start.sh:\n%s", string(startBytes))
	}
}

func TestInstallOpenJevMacOSGuardLinuxCUDAAndRemoteEndpoint(t *testing.T) {
	// 1. macOS local install rejected with actionable CUDA guidance.
	mgrMac := newFastTestManager(t)
	mgrMac.GOOS = "darwin"
	_, err := mgrMac.Install(context.Background(), ModelOpenJev, InstallOptions{})
	if err == nil || !strings.Contains(err.Error(), "Linux + NVIDIA CUDA") || !strings.Contains(err.Error(), "Kev or Hosted Jev API") {
		t.Fatalf("expected clear macOS CUDA error recommending Kev or Hosted Jev API, got: %v", err)
	}
	if mgrMac.IsInstalled(ModelOpenJev) {
		t.Fatal("macOS rejected openjev install must not mark installed")
	}

	// 2. Linux without nvidia-smi also fails with actionable CUDA error.
	mgrNoGPU := newFastTestManager(t)
	mgrNoGPU.GOOS = "linux"
	mgrNoGPU.LookPath = func(file string) (string, error) {
		if file == "nvidia-smi" {
			return "", errors.New("not found")
		}
		return "/usr/bin/" + file, nil
	}
	if _, err := mgrNoGPU.Install(context.Background(), ModelOpenJev, InstallOptions{}); err == nil || !strings.Contains(err.Error(), "NVIDIA CUDA") {
		t.Fatalf("expected missing nvidia-smi error, got %v", err)
	}

	// 3. Remote OpenJev server URL (non-loopback) succeeds when reachable, fails when unreachable.
	mgrRemote := newFastTestManager(t)
	mgrRemote.GOOS = "darwin" // even on macOS, remote endpoint works!
	var remoteReachable atomic.Bool
	mgrRemote.ProbeEndpoint = func(_ context.Context, _ string) bool { return remoteReachable.Load() }

	remoteURL := "https://openjev.internal.example/v1/systemone"
	if _, err := mgrRemote.Install(context.Background(), ModelOpenJev, InstallOptions{Endpoint: remoteURL}); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("expected unreachable remote error, got %v", err)
	}

	remoteReachable.Store(true)
	manifest, err := mgrRemote.Install(context.Background(), ModelOpenJev, InstallOptions{Endpoint: remoteURL})
	if err != nil {
		t.Fatalf("Install remote openjev failed: %v", err)
	}
	if manifest.Endpoint != remoteURL {
		t.Fatalf("manifest.Endpoint = %q, want %q", manifest.Endpoint, remoteURL)
	}
	if !mgrRemote.CheckHealth(context.Background(), ModelOpenJev, config.SystemOneConfig{ActiveModel: ModelOpenJev, Endpoint: remoteURL}) {
		t.Fatal("expected reachable remote openjev to report healthy")
	}

	// 4. Linux with NVIDIA CUDA installs OpenJev locally and launches Python wrapper.
	mgrLinux := newFastTestManager(t)
	mgrLinux.GOOS = "linux"
	mgrLinux.LookPath = func(file string) (string, error) { return "/usr/bin/" + file, nil }
	var cmds [][]string
	mgrLinux.ExecCmd = func(_ context.Context, _ string, _ []string, name string, args ...string) ([]byte, error) {
		cmds = append(cmds, append([]string{name}, args...))
		return []byte("ok"), nil
	}
	var linuxReady atomic.Bool
	mgrLinux.ProbeEndpoint = func(_ context.Context, _ string) bool { return linuxReady.Load() }
	mgrLinux.StartDaemon = func(dir, scriptPath, logPath string, env []string) (DaemonHandle, error) {
		linuxReady.Store(true)
		return DaemonHandle{PID: 88888}, nil
	}
	mgrLinux.ProcessAlive = func(int) bool { return true }
	mgrLinux.StopProcess = func(int) error { return nil }

	linuxManifest, err := mgrLinux.Install(context.Background(), ModelOpenJev, InstallOptions{})
	if err != nil {
		t.Fatalf("Install Linux CUDA openjev failed: %v", err)
	}
	if linuxManifest.Endpoint != "http://127.0.0.1:8788/v1/systemone" {
		t.Fatalf("unexpected openjev endpoint: %q", linuxManifest.Endpoint)
	}
	if len(cmds) != 3 || cmds[0][0] != "git" || cmds[2][0] != "uv" {
		t.Fatalf("unexpected openjev Linux commands: %v", cmds)
	}
	if _, err := os.Stat(filepath.Join(mgrLinux.Paths.SystemOneDir(ModelOpenJev), "server.py")); err != nil {
		t.Fatalf("expected server.py to be generated: %v", err)
	}
}

func TestHostedJevAPILifecycleAndHealth(t *testing.T) {
	mgr := newFastTestManager(t)
	envMap := map[string]string{}
	mgr.Getenv = func(k string) string { return envMap[k] }

	// Default install uses TYPESAFE_API_KEY and https://api.typesafe.ai/v1/systemone.
	manifest, err := mgr.Install(context.Background(), ModelJevAPI, InstallOptions{})
	if err != nil {
		t.Fatalf("Install jev-api failed: %v", err)
	}
	if !manifest.Hosted || manifest.APIKeyEnv != DefaultAPIKeyEnv || manifest.Endpoint != "https://api.typesafe.ai/v1/systemone" || len(manifest.Artifacts) != 0 {
		t.Fatalf("unexpected jev-api manifest: %+v", manifest)
	}

	cfg := config.SystemOneConfig{
		ActiveModel: ModelJevAPI,
		Endpoint:    manifest.Endpoint,
		APIKeyEnv:   manifest.APIKeyEnv,
	}

	// Missing API key env var -> installed & active, but unhealthy.
	status := mgr.Status(context.Background(), cfg)
	if status.Active != ModelJevAPI {
		t.Fatalf("status.Active = %q, want %q", status.Active, ModelJevAPI)
	}
	var jevStatus ModelStatus
	for _, m := range status.Models {
		if m.ID == ModelJevAPI {
			jevStatus = m
		}
	}
	if !jevStatus.Installed || !jevStatus.Active || jevStatus.Healthy {
		t.Fatalf("expected installed=true, active=true, healthy=false without env var: %+v", jevStatus)
	}

	// Set TYPESAFE_API_KEY -> healthy!
	envMap[DefaultAPIKeyEnv] = "sk-typesafe-token"
	if !mgr.CheckHealth(context.Background(), ModelJevAPI, cfg) {
		t.Fatal("expected jev-api to be healthy when TYPESAFE_API_KEY is set")
	}

	// Remove cleans up files on disk.
	removed, err := mgr.Remove(ModelJevAPI)
	if err != nil || !removed {
		t.Fatalf("Remove jev-api = (%v, %v), want (true, nil)", removed, err)
	}
	if mgr.IsInstalled(ModelJevAPI) {
		t.Fatal("expected jev-api to no longer be installed after Remove")
	}
}

func TestLocalModelInstallArtifactVerificationHealthAndRemove(t *testing.T) {
	runnerScript := []byte("#!/bin/sh\necho '{\"selected\":\"hard\",\"confidence\":0.95,\"matched_tags\":[\"debug\"]}'\n")
	runnerSum := SHA256Hex(runnerScript)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(runnerScript)
	}))
	defer srv.Close()

	mgr := newFastTestManager(t)
	mgr.HTTPClient = srv.Client()

	// Reject corrupt checksum during Install and leave no installed manifest.
	_, err := mgr.Install(context.Background(), ModelKev, InstallOptions{
		Endpoint: "local://kev",
		Artifacts: []ArtifactSpec{
			{Name: "kev", URL: srv.URL + "/kev", SHA256: "0000000000000000000000000000000000000000000000000000000000000000", Perm: store.ExecPerm},
		},
	})
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}
	if mgr.IsInstalled(ModelKev) {
		t.Fatal("corrupt install must not leave model installed")
	}

	// Valid artifact checksum installs executable runner atomically.
	manifest, err := mgr.Install(context.Background(), ModelKev, InstallOptions{
		Endpoint: "local://kev",
		Artifacts: []ArtifactSpec{
			{Name: "kev", URL: srv.URL + "/kev", SHA256: runnerSum, Perm: store.ExecPerm},
		},
	})
	if err != nil {
		t.Fatalf("Install kev with valid artifact failed: %v", err)
	}
	if manifest.RunnerPath == "" {
		t.Fatal("expected RunnerPath to be populated for executable artifact")
	}
	if _, ok := mgr.FindLocalRunner(ModelKev); !ok {
		t.Fatal("expected FindLocalRunner to locate installed executable")
	}
	if !mgr.CheckHealth(context.Background(), ModelKev, config.SystemOneConfig{ActiveModel: ModelKev, Endpoint: "local://kev"}) {
		t.Fatal("expected kev to be healthy with executable runner")
	}

	// Remove deletes entire directory cleanly.
	wasInstalled, err := mgr.Remove(ModelKev)
	if err != nil || !wasInstalled {
		t.Fatalf("Remove kev = (%v, %v), want (true, nil)", wasInstalled, err)
	}
	if _, statErr := os.Stat(mgr.Paths.SystemOneDir(ModelKev)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected system-one dir to be removed, stat err=%v", statErr)
	}
}

func TestInstallAndRemoveValidationErrors(t *testing.T) {
	mgr := newFastTestManager(t)

	for _, unknownID := range []string{"unknown-model", "laya-onnx"} {
		if _, err := mgr.Install(context.Background(), unknownID, InstallOptions{}); !errors.Is(err, ErrUnknownModel) {
			t.Fatalf("Install(%q): expected ErrUnknownModel, got %v", unknownID, err)
		}
		if _, err := mgr.Remove(unknownID); !errors.Is(err, ErrUnknownModel) {
			t.Fatalf("Remove(%q): expected ErrUnknownModel, got %v", unknownID, err)
		}
	}
	if _, err := mgr.Install(context.Background(), ModelJevAPI, InstallOptions{APIKeyEnv: "BAD-ENV-NAME!"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid api_key_env, got %v", err)
	}
	if _, err := mgr.Install(context.Background(), ModelKev, InstallOptions{Endpoint: "ftp://invalid"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid endpoint, got %v", err)
	}
}

func TestKevProbesV1ModelsAndOpenJevProbesHealth(t *testing.T) {
	mgr := newFastTestManager(t)

	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/v1/models" || r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	mgr.HTTPClient = srv.Client()

	if !mgr.probeEndpointWithMode(context.Background(), ModelKev, srv.URL+"/v1/systemone", true) {
		t.Fatal("expected kev probe against /v1/models to succeed")
	}
	if !mgr.probeEndpointWithMode(context.Background(), ModelOpenJev, srv.URL+"/v1/systemone", true) {
		t.Fatal("expected openjev probe against /health to succeed")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 2 || paths[0] != "/v1/models" || paths[1] != "/health" {
		t.Fatalf("unexpected probe paths: %v, want [/v1/models /health]", paths)
	}
}
