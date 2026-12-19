package classifier

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/store"
	"github.com/crathgeb/model-buddy/internal/sysone"
)

func TestSystemOneClassifierHTTPHappyPathAndBearerAuth(t *testing.T) {
	cfg := config.Default()

	var gotAuth string
	var gotContentType string
	var gotReq systemOneRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/v1/systemone" {
			t.Errorf("path = %s, want /v1/systemone", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"selected":"hard","confidence":0.94,"matched_tags":["race condition","architecture"]}`))
	}))
	defer srv.Close()

	cls := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: sysone.ModelJevAPI,
		Endpoint:    srv.URL + "/v1/systemone",
		APIKeyEnv:   "OPENROUTER_API_KEY",
		TimeoutMS:   500,
	}, store.Paths{})
	cls.HTTPClient = srv.Client()
	cls.Getenv = func(k string) string {
		if k == "OPENROUTER_API_KEY" {
			return "sk-secret-123"
		}
		return ""
	}

	prompt := "Untangle subtle OAuth token refresh concurrency bug"
	res, err := cls.Classify(context.Background(), ClassifyRequest{Prompt: prompt}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if res.ClassifierUsed != "system_one" {
		t.Fatalf("ClassifierUsed = %q, want system_one (fallback=%q)", res.ClassifierUsed, res.FallbackReason)
	}
	if res.LaneID != "hard" {
		t.Fatalf("LaneID = %q, want hard", res.LaneID)
	}
	if res.FallbackReason != "" {
		t.Fatalf("expected empty FallbackReason, got %q", res.FallbackReason)
	}
	if gotAuth != "Bearer sk-secret-123" {
		t.Fatalf("Authorization = %q, want Bearer sk-secret-123", gotAuth)
	}
	if !strings.HasPrefix(gotContentType, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", gotContentType)
	}
	if gotReq.Input != prompt {
		t.Fatalf("gotReq.Input = %q, want %q", gotReq.Input, prompt)
	}
	if len(gotReq.Options) != len(cfg.Lanes) {
		t.Fatalf("len(gotReq.Options) = %d, want %d", len(gotReq.Options), len(cfg.Lanes))
	}
	if gotReq.Options[0].ID != "hard" || gotReq.Options[0].Label != "Hard / Deep Work" || len(gotReq.Options[0].Tags) == 0 {
		t.Fatalf("unexpected first option: %+v", gotReq.Options[0])
	}
}

func TestSystemOneClassifierTimeoutDegradation(t *testing.T) {
	cfg := config.Default()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(750 * time.Millisecond):
			_, _ = w.Write([]byte(`{"selected":"quick","confidence":0.9,"matched_tags":[]}`))
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	// Exercise default 500ms timeout (TimeoutMS: 0 -> defaults to 500ms).
	cls := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: sysone.ModelKev,
		Endpoint:    srv.URL + "/v1/systemone",
		TimeoutMS:   0,
	}, store.Paths{})
	cls.HTTPClient = srv.Client()

	start := time.Now()
	res, err := cls.Classify(context.Background(), ClassifyRequest{
		Prompt: "Debug race condition in OAuth middleware",
	}, cfg.Lanes, cfg.DefaultLane)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Classify should degrade without error, got %v", err)
	}
	if res.ClassifierUsed != "deterministic" {
		t.Fatalf("ClassifierUsed = %q, want deterministic", res.ClassifierUsed)
	}
	if res.LaneID != "hard" {
		t.Fatalf("fallback FastRules LaneID = %q, want hard", res.LaneID)
	}
	if !strings.Contains(strings.ToLower(res.FallbackReason), "timed out") {
		t.Fatalf("expected timeout FallbackReason, got %q", res.FallbackReason)
	}
	if elapsed < 400*time.Millisecond || elapsed > 2*time.Second {
		t.Fatalf("unexpected timeout elapsed duration: %v", elapsed)
	}
}

func TestSystemOneClassifierHTTP500AndInvalidResponsesDegrade(t *testing.T) {
	cfg := config.Default()

	tests := []struct {
		name       string
		statusCode int
		body       string
		wantSubstr string
	}{
		{
			name:       "http_500",
			statusCode: http.StatusInternalServerError,
			body:       `{"error":"internal server error"}`,
			wantSubstr: "HTTP 500",
		},
		{
			name:       "malformed_json",
			statusCode: http.StatusOK,
			body:       `not valid json`,
			wantSubstr: "malformed JSON",
		},
		{
			name:       "unknown_lane_id",
			statusCode: http.StatusOK,
			body:       `{"selected":"nonexistent-lane","confidence":0.88,"matched_tags":["debug"]}`,
			wantSubstr: "unknown lane",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			cls := NewSystemOneClassifier(config.SystemOneConfig{
				ActiveModel: sysone.ModelOpenJev,
				Endpoint:    srv.URL + "/v1/systemone",
				TimeoutMS:   500,
			}, store.Paths{})
			cls.HTTPClient = srv.Client()

			res, err := cls.Classify(context.Background(), ClassifyRequest{
				Prompt: "Write unit tests and refactor the API endpoint",
			}, cfg.Lanes, cfg.DefaultLane)
			if err != nil {
				t.Fatalf("Classify should degrade cleanly, got err: %v", err)
			}
			if res.ClassifierUsed != "deterministic" {
				t.Fatalf("ClassifierUsed = %q, want deterministic", res.ClassifierUsed)
			}
			if res.LaneID != "everyday" {
				t.Fatalf("LaneID = %q, want everyday", res.LaneID)
			}
			if !strings.Contains(res.FallbackReason, tc.wantSubstr) {
				t.Fatalf("FallbackReason = %q, want substring %q", res.FallbackReason, tc.wantSubstr)
			}
		})
	}
}

func TestSystemOneClassifierExplicitLaneBypassesHTTP(t *testing.T) {
	cfg := config.Default()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	cls := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: sysone.ModelKev,
		Endpoint:    srv.URL + "/v1/systemone",
		TimeoutMS:   500,
	}, store.Paths{})
	cls.HTTPClient = srv.Client()

	res, err := cls.Classify(context.Background(), ClassifyRequest{
		Prompt:       "anything",
		ExplicitLane: "quick",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if res.LaneID != "quick" || res.ClassifierUsed != "explicit" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls when explicit lane set, got %d", calls.Load())
	}
}

func TestSystemOneClassifierLocalLayaONNXRunner(t *testing.T) {
	cfg := config.Default()
	base := t.TempDir()
	paths := store.Paths{
		ConfigDir: filepath.Join(base, "cfg"),
		StateDir:  filepath.Join(base, "state"),
	}

	// 1. Missing runner -> degrades cleanly to FastRulesClassifier.
	clsMissing := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: sysone.ModelLayaONNX,
		Endpoint:    "local://laya-onnx",
		TimeoutMS:   500,
	}, paths)
	res, err := clsMissing.Classify(context.Background(), ClassifyRequest{
		Prompt: "Fix typo in readme docs",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("missing runner should degrade, got err: %v", err)
	}
	if res.ClassifierUsed != "deterministic" || res.LaneID != "quick" || res.FallbackReason == "" {
		t.Fatalf("unexpected missing runner degradation result: %+v", res)
	}

	// 2. Installed executable runner under ~/.local/state/model-buddy/system-one/laya-onnx/laya-onnx -> happy path!
	runnerDir := paths.SystemOneDir(sysone.ModelLayaONNX)
	if err := os.MkdirAll(runnerDir, store.DirPerm); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	runnerPath := filepath.Join(runnerDir, "laya-onnx")
	script := `#!/bin/sh
cat > /dev/null
printf '{"selected":"hard","confidence":0.97,"matched_tags":["distributed","concurrency"]}\n'
`
	if err := os.WriteFile(runnerPath, []byte(script), 0755); err != nil {
		t.Fatalf("WriteFile runner: %v", err)
	}

	clsLocal := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: sysone.ModelLayaONNX,
		Endpoint:    "local://laya-onnx",
		TimeoutMS:   1000,
	}, paths)
	res, err = clsLocal.Classify(context.Background(), ClassifyRequest{
		Prompt: "Completely ambiguous prompt without explicit keywords",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("local runner Classify: %v", err)
	}
	if res.ClassifierUsed != "system_one" || res.LaneID != "hard" || res.FallbackReason != "" {
		t.Fatalf("unexpected local runner result: %+v", res)
	}
	if len(res.MatchedTags) != 2 || res.MatchedTags[0] != "distributed" {
		t.Fatalf("unexpected matched_tags: %v", res.MatchedTags)
	}
}
