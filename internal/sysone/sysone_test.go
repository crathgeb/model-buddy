package sysone

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestCatalogEntries(t *testing.T) {
	entries := Catalog()
	if len(entries) != 4 {
		t.Fatalf("expected 4 catalog entries, got %d", len(entries))
	}

	wantIDs := []string{ModelLayaONNX, ModelKev, ModelOpenJev, ModelJevAPI}
	for i, want := range wantIDs {
		if entries[i].ID != want {
			t.Errorf("entries[%d].ID = %q, want %q", i, entries[i].ID, want)
		}
		got, ok := CatalogByID(want)
		if !ok {
			t.Errorf("CatalogByID(%q) returned false", want)
		}
		if got.Name == "" || got.Badge == "" || got.Runtime == "" || got.Size == "" || got.Latency == "" || got.DefaultEndpoint == "" {
			t.Errorf("CatalogByID(%q) missing required metadata: %+v", want, got)
		}
	}

	if _, ok := CatalogByID("nonexistent"); ok {
		t.Fatal("expected CatalogByID(nonexistent) to return false")
	}

	jev, _ := CatalogByID(ModelJevAPI)
	if !jev.Hosted || jev.Size != "0 MB" || jev.DefaultAPIKeyEnv != DefaultAPIKeyEnv {
		t.Fatalf("unexpected jev-api catalog entry: %+v", jev)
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

func TestHostedJevAPILifecycleAndHealth(t *testing.T) {
	paths := testPaths(t)
	envMap := map[string]string{}
	mgr := NewManager(paths)
	mgr.Now = func() time.Time { return time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC) }
	mgr.Getenv = func(k string) string { return envMap[k] }

	// Point jev-api at a local httptest server so reachability is exercised too.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	manifest, err := mgr.Install(context.Background(), ModelJevAPI, InstallOptions{
		APIKeyEnv: "CUSTOM_JEV_KEY",
		Endpoint:  srv.URL + "/v1/systemone",
	})
	if err != nil {
		t.Fatalf("Install jev-api failed: %v", err)
	}
	if !manifest.Hosted || manifest.APIKeyEnv != "CUSTOM_JEV_KEY" || len(manifest.Artifacts) != 0 {
		t.Fatalf("unexpected jev-api manifest (expected 0 MB download): %+v", manifest)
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

	// Set API key env var -> healthy!
	envMap["CUSTOM_JEV_KEY"] = "sk-test-token"
	if !mgr.CheckHealth(context.Background(), ModelJevAPI, cfg) {
		t.Fatal("expected jev-api to be healthy when env var is set and endpoint is reachable")
	}

	// Close server -> loopback endpoint unreachable -> unhealthy!
	srv.Close()
	if mgr.CheckHealth(context.Background(), ModelJevAPI, cfg) {
		t.Fatal("expected jev-api to be unhealthy when loopback endpoint is unreachable")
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
	paths := testPaths(t)
	runnerScript := []byte("#!/bin/sh\necho '{\"selected\":\"hard\",\"confidence\":0.95,\"matched_tags\":[\"debug\"]}'\n")
	runnerSum := SHA256Hex(runnerScript)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(runnerScript)
	}))
	defer srv.Close()

	mgr := NewManager(paths)
	mgr.HTTPClient = srv.Client()

	// Reject corrupt checksum during Install and leave no installed manifest.
	_, err := mgr.Install(context.Background(), ModelLayaONNX, InstallOptions{
		Artifacts: []ArtifactSpec{
			{Name: "laya-onnx", URL: srv.URL + "/laya-onnx", SHA256: "0000000000000000000000000000000000000000000000000000000000000000", Perm: store.ExecPerm},
		},
	})
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}
	if mgr.IsInstalled(ModelLayaONNX) {
		t.Fatal("corrupt install must not leave model installed")
	}

	// Valid artifact checksum installs executable runner atomically.
	manifest, err := mgr.Install(context.Background(), ModelLayaONNX, InstallOptions{
		Artifacts: []ArtifactSpec{
			{Name: "laya-onnx", URL: srv.URL + "/laya-onnx", SHA256: runnerSum, Perm: store.ExecPerm},
		},
	})
	if err != nil {
		t.Fatalf("Install laya-onnx with valid artifact failed: %v", err)
	}
	if manifest.RunnerPath == "" {
		t.Fatal("expected RunnerPath to be populated for executable artifact")
	}
	if _, ok := mgr.FindLocalRunner(ModelLayaONNX); !ok {
		t.Fatal("expected FindLocalRunner to locate installed executable")
	}
	if !mgr.CheckHealth(context.Background(), ModelLayaONNX, config.SystemOneConfig{ActiveModel: ModelLayaONNX, Endpoint: "local://laya-onnx"}) {
		t.Fatal("expected laya-onnx to be healthy with executable runner")
	}

	// Remove deletes entire directory cleanly.
	wasInstalled, err := mgr.Remove(ModelLayaONNX)
	if err != nil || !wasInstalled {
		t.Fatalf("Remove laya-onnx = (%v, %v), want (true, nil)", wasInstalled, err)
	}
	if _, statErr := os.Stat(paths.SystemOneDir(ModelLayaONNX)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected system-one dir to be removed, stat err=%v", statErr)
	}
}

func TestInstallAndRemoveValidationErrors(t *testing.T) {
	mgr := NewManager(testPaths(t))

	if _, err := mgr.Install(context.Background(), "unknown-model", InstallOptions{}); !errors.Is(err, ErrUnknownModel) {
		t.Fatalf("expected ErrUnknownModel, got %v", err)
	}
	if _, err := mgr.Remove("unknown-model"); !errors.Is(err, ErrUnknownModel) {
		t.Fatalf("expected ErrUnknownModel on Remove, got %v", err)
	}
	if _, err := mgr.Install(context.Background(), ModelJevAPI, InstallOptions{APIKeyEnv: "BAD-ENV-NAME!"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid api_key_env, got %v", err)
	}
	if _, err := mgr.Install(context.Background(), ModelKev, InstallOptions{Endpoint: "ftp://invalid"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid endpoint, got %v", err)
	}
}
