package classifier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/store"
	"github.com/crathgeb/model-buddy/internal/sysone"
)

const (
	defaultSystemOneTimeoutMS = 500
	maxSystemOneRespBytes     = 1 << 20 // 1 MiB
)

type systemOneOption struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	Tags  []string `json:"tags"`
}

type systemOneRequest struct {
	Input   string            `json:"input"`
	Options []systemOneOption `json:"options"`
}

type systemOneResponse struct {
	Selected    string   `json:"selected"`
	Confidence  float64  `json:"confidence"`
	MatchedTags []string `json:"matched_tags"`
}

// SystemOneClassifier routes task descriptions via a System One /v1/systemone
// HTTP service (Kev, OpenJev, Hosted Jev API) or a managed local laya-onnx runner.
// Any error, timeout, malformed response, or unknown lane automatically degrades
// to FastRulesClassifier with FallbackReason populated.
type SystemOneClassifier struct {
	Config     config.SystemOneConfig
	Paths      store.Paths
	Fallback   *FastRulesClassifier
	HTTPClient *http.Client
	RunnerPath string
	Getenv     func(string) string
}

// NewSystemOneClassifier constructs a SystemOneClassifier backed by cfg and paths.
func NewSystemOneClassifier(cfg config.SystemOneConfig, paths store.Paths) *SystemOneClassifier {
	return &SystemOneClassifier{
		Config:     cfg,
		Paths:      paths,
		Fallback:   NewFastRulesClassifier(),
		HTTPClient: &http.Client{},
		Getenv:     os.Getenv,
	}
}

func (s *SystemOneClassifier) fallbackClassifier() *FastRulesClassifier {
	if s.Fallback != nil {
		return s.Fallback
	}
	return NewFastRulesClassifier()
}

func (s *SystemOneClassifier) paths() store.Paths {
	if s.Paths.ConfigDir == "" && s.Paths.StateDir == "" {
		return store.DefaultPaths()
	}
	return s.Paths
}

func (s *SystemOneClassifier) getenv(key string) string {
	if s.Getenv != nil {
		return s.Getenv(key)
	}
	return os.Getenv(key)
}

func (s *SystemOneClassifier) httpClient() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return &http.Client{}
}

func (s *SystemOneClassifier) timeout() (time.Duration, int) {
	ms := s.Config.TimeoutMS
	if ms <= 0 {
		ms = defaultSystemOneTimeoutMS
	}
	return time.Duration(ms) * time.Millisecond, ms
}

// Classify classifies req using System One, degrading cleanly to FastRulesClassifier on any failure.
func (s *SystemOneClassifier) Classify(ctx context.Context, req ClassifyRequest, lanes []config.Lane, defaultLane string) (ClassifyResult, error) {
	if len(lanes) == 0 {
		return ClassifyResult{}, errors.New("no routing lanes configured")
	}

	// Explicit --lane always bypasses non-deterministic classifiers.
	if strings.TrimSpace(req.ExplicitLane) != "" {
		return s.fallbackClassifier().Classify(ctx, req, lanes, defaultLane)
	}

	activeModel := strings.TrimSpace(s.Config.ActiveModel)
	endpoint := strings.TrimSpace(s.Config.Endpoint)
	if activeModel == "" && endpoint == "" && strings.TrimSpace(s.RunnerPath) == "" {
		return s.degrade(ctx, req, lanes, defaultLane, "system_one classifier not configured; fell back to deterministic fast rules")
	}

	if endpoint == "" {
		if entry, ok := sysone.CatalogByID(activeModel); ok {
			endpoint = entry.DefaultEndpoint
		} else if strings.TrimSpace(s.RunnerPath) != "" {
			endpoint = "local://" + sysone.ModelLayaONNX
		} else {
			return s.degrade(ctx, req, lanes, defaultLane, fmt.Sprintf("system_one model %q unknown and no endpoint configured", activeModel))
		}
	}

	payload := buildSystemOneRequest(req, lanes)
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return s.degrade(ctx, req, lanes, defaultLane, fmt.Sprintf("system_one failed to encode request: %v", err))
	}

	var resp systemOneResponse
	switch {
	case strings.HasPrefix(endpoint, "local://"):
		modelID := strings.TrimSpace(strings.TrimPrefix(endpoint, "local://"))
		if modelID == "" {
			modelID = activeModel
		}
		if modelID == "" {
			modelID = sysone.ModelLayaONNX
		}
		var reason string
		resp, reason = s.invokeLocalRunner(ctx, modelID, payloadBytes)
		if reason != "" {
			return s.degrade(ctx, req, lanes, defaultLane, reason)
		}

	case strings.HasPrefix(endpoint, "http://"), strings.HasPrefix(endpoint, "https://"):
		var reason string
		resp, reason = s.invokeHTTP(ctx, endpoint, payloadBytes)
		if reason != "" {
			return s.degrade(ctx, req, lanes, defaultLane, reason)
		}

	default:
		return s.degrade(ctx, req, lanes, defaultLane, fmt.Sprintf("system_one unsupported endpoint %q", endpoint))
	}

	selected := strings.TrimSpace(resp.Selected)
	if !laneExists(lanes, selected) {
		return s.degrade(ctx, req, lanes, defaultLane, fmt.Sprintf("system_one returned unknown lane %q", selected))
	}

	return ClassifyResult{
		LaneID:         selected,
		MatchedTags:    normalizeMatchedTags(resp.MatchedTags),
		ClassifierUsed: "system_one",
	}, nil
}

func (s *SystemOneClassifier) invokeHTTP(ctx context.Context, endpoint string, payloadBytes []byte) (systemOneResponse, string) {
	timeout, timeoutMS := s.timeout()
	tCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(tCtx, http.MethodPost, endpoint, bytes.NewReader(payloadBytes))
	if err != nil {
		return systemOneResponse{}, fmt.Sprintf("system_one invalid endpoint %q: %v", endpoint, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	if apiKeyEnv := strings.TrimSpace(s.Config.APIKeyEnv); apiKeyEnv != "" {
		if token := strings.TrimSpace(s.getenv(apiKeyEnv)); token != "" {
			httpReq.Header.Set("Authorization", "Bearer "+token)
		}
	}

	resp, err := s.httpClient().Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(tCtx.Err(), context.DeadlineExceeded) {
			return systemOneResponse{}, fmt.Sprintf("system_one HTTP request timed out after %dms", timeoutMS)
		}
		return systemOneResponse{}, fmt.Sprintf("system_one HTTP request failed: %v", err)
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxSystemOneRespBytes))
	if readErr != nil {
		if errors.Is(readErr, context.DeadlineExceeded) || errors.Is(tCtx.Err(), context.DeadlineExceeded) {
			return systemOneResponse{}, fmt.Sprintf("system_one HTTP response timed out after %dms", timeoutMS)
		}
		return systemOneResponse{}, fmt.Sprintf("system_one read response failed: %v", readErr)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return systemOneResponse{}, fmt.Sprintf("system_one HTTP %d from %s", resp.StatusCode, endpoint)
	}

	var parsed systemOneResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return systemOneResponse{}, fmt.Sprintf("system_one returned malformed JSON: %v", err)
	}
	return parsed, ""
}

func (s *SystemOneClassifier) invokeLocalRunner(ctx context.Context, modelID string, payloadBytes []byte) (systemOneResponse, string) {
	runnerPath := strings.TrimSpace(s.RunnerPath)
	if runnerPath == "" {
		mgr := sysone.NewManager(s.paths())
		found, ok := mgr.FindLocalRunner(modelID)
		if !ok {
			return systemOneResponse{}, fmt.Sprintf("system_one local runner for %q not installed or not executable", modelID)
		}
		runnerPath = found
	} else {
		info, err := os.Stat(runnerPath)
		if err != nil || info.IsDir() || info.Mode().Perm()&0111 == 0 {
			return systemOneResponse{}, fmt.Sprintf("system_one local runner %q not executable", runnerPath)
		}
	}

	timeout, timeoutMS := s.timeout()
	tCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(tCtx, runnerPath)
	cmd.Stdin = bytes.NewReader(payloadBytes)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if errors.Is(tCtx.Err(), context.DeadlineExceeded) {
			return systemOneResponse{}, fmt.Sprintf("system_one local runner timed out after %dms", timeoutMS)
		}
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return systemOneResponse{}, fmt.Sprintf("system_one local runner failed: %v (%s)", err, errMsg)
		}
		return systemOneResponse{}, fmt.Sprintf("system_one local runner failed: %v", err)
	}

	var parsed systemOneResponse
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &parsed); err != nil {
		return systemOneResponse{}, fmt.Sprintf("system_one local runner returned malformed JSON: %v", err)
	}
	return parsed, ""
}

func (s *SystemOneClassifier) degrade(ctx context.Context, req ClassifyRequest, lanes []config.Lane, defaultLane, reason string) (ClassifyResult, error) {
	res, err := s.fallbackClassifier().Classify(ctx, req, lanes, defaultLane)
	if err != nil {
		return ClassifyResult{}, err
	}
	res.ClassifierUsed = "deterministic"
	res.FallbackReason = reason
	return res, nil
}

func buildSystemOneRequest(req ClassifyRequest, lanes []config.Lane) systemOneRequest {
	input := req.Prompt
	if len(req.ExplicitTags) > 0 {
		tagsJoined := strings.Join(req.ExplicitTags, ", ")
		if strings.TrimSpace(input) == "" {
			input = tagsJoined
		} else {
			input = fmt.Sprintf("%s (tags: %s)", input, tagsJoined)
		}
	}

	opts := make([]systemOneOption, 0, len(lanes))
	for _, l := range lanes {
		tags := make([]string, len(l.Tags))
		copy(tags, l.Tags)
		opts = append(opts, systemOneOption{
			ID:    l.ID,
			Label: l.Name,
			Tags:  tags,
		})
	}
	return systemOneRequest{
		Input:   input,
		Options: opts,
	}
}

func laneExists(lanes []config.Lane, id string) bool {
	if id == "" {
		return false
	}
	for _, l := range lanes {
		if l.ID == id {
			return true
		}
	}
	return false
}

func normalizeMatchedTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := make(map[string]bool, len(tags))
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}
