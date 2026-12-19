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

func TestSystemOneClassifierCanonicalWireProtocolAndBearerAuth(t *testing.T) {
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
		_, _ = w.Write([]byte(`{
			"model": "jev-latest",
			"answers": {
				"lane": {
					"type": "choice",
					"choice": "hard",
					"probabilities": {"hard": 0.94, "everyday": 0.05, "quick": 0.01},
					"confidence": 0.94,
					"answer_confidence": 0.94
				}
			}
		}`))
	}))
	defer srv.Close()

	cls := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: sysone.ModelJevAPI,
		Endpoint:    srv.URL + "/v1/systemone",
		APIKeyEnv:   "TYPESAFE_API_KEY",
		TimeoutMS:   500,
	}, store.Paths{})
	cls.HTTPClient = srv.Client()
	cls.Getenv = func(k string) string {
		if k == "TYPESAFE_API_KEY" {
			return "sk-secret-123"
		}
		return ""
	}

	prompt := "Untangle subtle OAuth race condition and concurrency bug"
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

	// Verify canonical TypeSafe /v1/systemone request shape.
	if gotReq.State != prompt {
		t.Fatalf("gotReq.State = %q, want %q", gotReq.State, prompt)
	}
	if gotReq.Model != "jev-latest" {
		t.Fatalf("gotReq.Model = %q, want jev-latest", gotReq.Model)
	}
	laneQ, ok := gotReq.Questions["lane"]
	if !ok {
		t.Fatalf("expected questions.lane in request, got %+v", gotReq.Questions)
	}
	if laneQ.Type != "choice" {
		t.Fatalf("questions.lane.type = %q, want choice", laneQ.Type)
	}
	if laneQ.Instructions != systemOneLaneInstructions {
		t.Fatalf("questions.lane.instructions = %q, want %q", laneQ.Instructions, systemOneLaneInstructions)
	}
	if len(laneQ.Criteria) != len(cfg.Lanes) {
		t.Fatalf("len(criteria) = %d, want %d", len(laneQ.Criteria), len(cfg.Lanes))
	}
	if !strings.HasPrefix(laneQ.Criteria["hard"], "Hard / Deep Work: ") || !strings.Contains(laneQ.Criteria["hard"], "race condition") {
		t.Fatalf("unexpected criteria[hard]: %q", laneQ.Criteria["hard"])
	}

	// matched_tags was absent in TypeSafe response -> auto-populated from FastRules on selected lane ("hard").
	if len(res.MatchedTags) < 2 {
		t.Fatalf("expected FastRules-populated matched_tags for selected lane, got %v", res.MatchedTags)
	}
	joined := strings.Join(res.MatchedTags, ",")
	if !strings.Contains(joined, "race condition") || !strings.Contains(joined, "concurrency") {
		t.Fatalf("expected matched_tags to contain race condition & concurrency, got %v", res.MatchedTags)
	}
}

func TestSystemOneClassifierPopulatesMatchedTagsWithoutChangingSelectedLane(t *testing.T) {
	cfg := config.Default()

	// Prompt has "typo" (quick lane tag), but System One deliberately chooses "hard".
	// Matched tags must only inspect the selected lane ("hard"), without changing the lane to "quick".
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"model": "kev",
			"answers": {
				"lane": {
					"type": "choice",
					"choice": "hard",
					"answer_confidence": 0.89
				}
			}
		}`))
	}))
	defer srv.Close()

	cls := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: sysone.ModelKev,
		Endpoint:    srv.URL + "/v1/systemone",
		TimeoutMS:   500,
	}, store.Paths{})
	cls.HTTPClient = srv.Client()

	res, err := cls.Classify(context.Background(), ClassifyRequest{
		Prompt: "Fix typo in readme docs",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if res.ClassifierUsed != "system_one" || res.LaneID != "hard" {
		t.Fatalf("expected system_one to keep lane=hard, got %+v", res)
	}
	if len(res.MatchedTags) != 0 {
		t.Fatalf("expected empty matched_tags for hard lane on typo prompt, got %v", res.MatchedTags)
	}
}

func TestSystemOneClassifierLegacyResponseFallback(t *testing.T) {
	cfg := config.Default()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"selected":"everyday","confidence":0.91,"matched_tags":["Refactor","Unit Test"]}`))
	}))
	defer srv.Close()

	cls := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: sysone.ModelKev,
		Endpoint:    srv.URL + "/v1/systemone",
		TimeoutMS:   500,
	}, store.Paths{})
	cls.HTTPClient = srv.Client()

	res, err := cls.Classify(context.Background(), ClassifyRequest{
		Prompt: "Clean up billing handler",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if res.ClassifierUsed != "system_one" || res.LaneID != "everyday" {
		t.Fatalf("unexpected legacy result: %+v", res)
	}
	if len(res.MatchedTags) != 2 || res.MatchedTags[0] != "refactor" || res.MatchedTags[1] != "unit test" {
		t.Fatalf("unexpected legacy matched_tags: %v", res.MatchedTags)
	}
}

func TestSystemOneClassifierDefaultTimeout(t *testing.T) {
	if DefaultSystemOneTimeoutMS != 2500 {
		t.Fatalf("DefaultSystemOneTimeoutMS = %d, want 2500", DefaultSystemOneTimeoutMS)
	}
	cls := NewSystemOneClassifier(config.SystemOneConfig{TimeoutMS: 0}, store.Paths{})
	d, ms := cls.timeout()
	if ms != DefaultSystemOneTimeoutMS || d != 2500*time.Millisecond {
		t.Fatalf("default timeout() = (%v, %d), want (2.5s, 2500)", d, ms)
	}
}

func TestSystemOneClassifierTimeoutDegradation(t *testing.T) {
	cfg := config.Default()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(400 * time.Millisecond):
			_, _ = w.Write([]byte(`{"model":"kev","answers":{"lane":{"type":"choice","choice":"quick","confidence":0.9}}}`))
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	// Use an explicit short timeout (80ms) to keep timeout-degradation testing fast.
	cls := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: sysone.ModelKev,
		Endpoint:    srv.URL + "/v1/systemone",
		TimeoutMS:   80,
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
	if !strings.Contains(strings.ToLower(res.FallbackReason), "timed out") || !strings.Contains(res.FallbackReason, "80ms") {
		t.Fatalf("expected 80ms timeout FallbackReason, got %q", res.FallbackReason)
	}
	if elapsed < 50*time.Millisecond || elapsed > 1*time.Second {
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
			name:       "unknown_canonical_lane_id",
			statusCode: http.StatusOK,
			body:       `{"model":"openjev","answers":{"lane":{"type":"choice","choice":"nonexistent-lane","confidence":0.88}}}`,
			wantSubstr: "unknown lane",
		},
		{
			name:       "unknown_legacy_lane_id",
			statusCode: http.StatusOK,
			body:       `{"selected":"nonexistent-lane","confidence":0.88,"matched_tags":["debug"]}`,
			wantSubstr: "unknown lane",
		},
		{
			name:       "empty_answers",
			statusCode: http.StatusOK,
			body:       `{"model":"openjev","answers":{}}`,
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

func TestSystemOneClassifierLocalRunner(t *testing.T) {
	cfg := config.Default()
	base := t.TempDir()
	paths := store.Paths{
		ConfigDir: filepath.Join(base, "cfg"),
		StateDir:  filepath.Join(base, "state"),
	}

	// 1. Missing runner -> degrades cleanly to FastRulesClassifier.
	clsMissing := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: sysone.ModelKev,
		Endpoint:    "local://kev",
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

	// 2. Installed executable runner receiving canonical TypeSafe JSON on stdin -> happy path.
	runnerDir := paths.SystemOneDir(sysone.ModelKev)
	if err := os.MkdirAll(runnerDir, store.DirPerm); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	stdinCapture := filepath.Join(base, "stdin.json")
	runnerPath := filepath.Join(runnerDir, "kev")
	script := "#!/bin/sh\ncat > " + stdinCapture + "\n" +
		`printf '{"model":"kev","answers":{"lane":{"type":"choice","choice":"hard","confidence":0.97}}}\n'` + "\n"
	if err := os.WriteFile(runnerPath, []byte(script), 0755); err != nil {
		t.Fatalf("WriteFile runner: %v", err)
	}

	clsLocal := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: sysone.ModelKev,
		Endpoint:    "local://kev",
		TimeoutMS:   1000,
	}, paths)
	res, err = clsLocal.Classify(context.Background(), ClassifyRequest{
		Prompt: "Investigate distributed concurrency bottleneck",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("local runner Classify: %v", err)
	}
	if res.ClassifierUsed != "system_one" || res.LaneID != "hard" || res.FallbackReason != "" {
		t.Fatalf("unexpected local runner result: %+v", res)
	}
	if len(res.MatchedTags) != 2 {
		t.Fatalf("expected FastRules matched_tags [concurrency, distributed], got %v", res.MatchedTags)
	}

	// Verify canonical request was piped to stdin.
	rawIn, err := os.ReadFile(stdinCapture)
	if err != nil {
		t.Fatalf("read captured stdin: %v", err)
	}
	var piped systemOneRequest
	if err := json.Unmarshal(rawIn, &piped); err != nil {
		t.Fatalf("unmarshal piped request: %v", err)
	}
	if piped.Model != "kev" || piped.Questions["lane"].Type != "choice" {
		t.Fatalf("unexpected piped canonical request: %+v", piped)
	}
}

func TestSystemOneClassifierLegacyRemovedModelDegradesCleanly(t *testing.T) {
	cfg := config.Default()

	// Legacy config referencing removed laya-onnx without an endpoint degrades cleanly to Fast Rules.
	clsLegacy := NewSystemOneClassifier(config.SystemOneConfig{
		ActiveModel: "laya-onnx",
		TimeoutMS:   500,
	}, store.Paths{})
	res, err := clsLegacy.Classify(context.Background(), ClassifyRequest{
		Prompt: "Debug race condition in OAuth middleware",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("legacy laya-onnx config should degrade cleanly, got err: %v", err)
	}
	if res.ClassifierUsed != "deterministic" || res.LaneID != "hard" || !strings.Contains(res.FallbackReason, "laya-onnx") {
		t.Fatalf("unexpected legacy degradation result: %+v", res)
	}
}
