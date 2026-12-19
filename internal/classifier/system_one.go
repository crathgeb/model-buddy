package classifier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/store"
	"github.com/crathgeb/model-buddy/internal/sysone"
)

const (
	DefaultSystemOneTimeoutMS   = config.DefaultSystemOneTimeoutMS
	MaxSystemOneStateRunes      = 4000
	maxSystemOneRespBytes       = 1 << 20 // 1 MiB
	laneInstructions            = "Select the lane matching the task's complexity and required reasoning effort, preferring the lightest capable lane."
	systemOneLaneQuestionKey    = "lane"
	systemOneChoiceQuestionType = "choice"
)

type systemOneQuestion struct {
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria"`
	// criteriaOrder is the order Criteria keys are serialized in. The model's
	// answer is sensitive to it, so it follows the configured lane order rather
	// than encoding/json's alphabetical map order.
	criteriaOrder []string
}

// MarshalJSON writes criteria in criteriaOrder.
func (q systemOneQuestion) MarshalJSON() ([]byte, error) {
	var criteria bytes.Buffer
	criteria.WriteByte('{')
	for i, key := range q.criteriaOrder {
		k, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(q.Criteria[key])
		if err != nil {
			return nil, err
		}
		if i > 0 {
			criteria.WriteByte(',')
		}
		criteria.Write(k)
		criteria.WriteByte(':')
		criteria.Write(v)
	}
	criteria.WriteByte('}')
	return json.Marshal(struct {
		Type         string          `json:"type"`
		Instructions string          `json:"instructions"`
		Criteria     json.RawMessage `json:"criteria"`
	}{q.Type, q.Instructions, criteria.Bytes()})
}

type systemOneRequest struct {
	State     string                       `json:"state"`
	Model     string                       `json:"model,omitempty"`
	Questions map[string]systemOneQuestion `json:"questions"`
}

type systemOneChoiceAnswer struct {
	Type             string             `json:"type,omitempty"`
	Choice           string             `json:"choice,omitempty"`
	Probabilities    map[string]float64 `json:"probabilities,omitempty"`
	Confidence       float64            `json:"confidence,omitempty"`
	AnswerConfidence float64            `json:"answer_confidence,omitempty"`
	MatchedTags      []string           `json:"matched_tags,omitempty"`
}

type rawSystemOneResponse struct {
	Model       string                           `json:"model,omitempty"`
	Answers     map[string]systemOneChoiceAnswer `json:"answers,omitempty"`
	Selected    string                           `json:"selected,omitempty"`
	Confidence  float64                          `json:"confidence,omitempty"`
	MatchedTags []string                         `json:"matched_tags,omitempty"`
}

type systemOneResponse struct {
	Selected    string
	Confidence  float64
	MatchedTags []string
}

// SystemOneClassifier routes task descriptions via a System One /v1/systemone
// HTTP service (Kev, OpenJev, Hosted Jev API) or a managed local runner.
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
		ms = DefaultSystemOneTimeoutMS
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
			endpoint = "local://" + sysone.ModelKev
		} else {
			return s.degrade(ctx, req, lanes, defaultLane, fmt.Sprintf("system_one model %q unknown and no endpoint configured", activeModel))
		}
	}

	payload := buildSystemOneRequest(req, lanes, activeModel)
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
			modelID = sysone.ModelKev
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
	selectedLane, ok := findLaneByID(lanes, selected)
	if !ok {
		return s.degrade(ctx, req, lanes, defaultLane, fmt.Sprintf("system_one returned unknown lane %q", selected))
	}

	matchedTags := normalizeMatchedTags(resp.MatchedTags)
	if len(matchedTags) == 0 {
		matchedTags = normalizeMatchedTags(matchTagsForLane(req, selectedLane))
	}

	return ClassifyResult{
		LaneID:         selectedLane.ID,
		MatchedTags:    matchedTags,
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

	if !isLoopbackHost(httpReq.URL.Hostname()) {
		if apiKeyEnv := strings.TrimSpace(s.Config.APIKeyEnv); apiKeyEnv != "" {
			if token := strings.TrimSpace(s.getenv(apiKeyEnv)); token != "" {
				httpReq.Header.Set("Authorization", "Bearer "+token)
			}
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

	parsed, err := parseSystemOneResponse(body)
	if err != nil {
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

	parsed, err := parseSystemOneResponse(bytes.TrimSpace(stdout.Bytes()))
	if err != nil {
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

func buildSystemOneRequest(req ClassifyRequest, lanes []config.Lane, activeModel string) systemOneRequest {
	stateText := req.Prompt
	if len(req.ExplicitTags) > 0 {
		tagsJoined := strings.Join(req.ExplicitTags, ", ")
		if strings.TrimSpace(stateText) == "" {
			stateText = truncateRunes(tagsJoined, MaxSystemOneStateRunes)
		} else {
			suffix := fmt.Sprintf(" (tags: %s)", tagsJoined)
			suffixRunes := utf8.RuneCountInString(suffix)
			if suffixRunes < MaxSystemOneStateRunes {
				stateText = truncateRunes(stateText, MaxSystemOneStateRunes-suffixRunes) + suffix
			} else {
				stateText = truncateRunes(stateText+suffix, MaxSystemOneStateRunes)
			}
		}
	} else {
		stateText = truncateRunes(stateText, MaxSystemOneStateRunes)
	}

	criteria := make(map[string]string, len(lanes))
	order := make([]string, 0, len(lanes))
	for _, l := range lanes {
		if _, seen := criteria[l.ID]; !seen {
			order = append(order, l.ID)
		}
		criteria[l.ID] = laneCriterion(l)
	}

	return systemOneRequest{
		State: stateText,
		Model: systemOneModelAlias(activeModel),
		Questions: map[string]systemOneQuestion{
			systemOneLaneQuestionKey: {
				Type:         systemOneChoiceQuestionType,
				Instructions: laneInstructions,
				Criteria:     criteria,

				criteriaOrder: order,
			},
		},
	}
}

// laneCriterion renders "<Name>: <description> Examples: <tags>", omitting
// whichever of description and tags the lane lacks.
func laneCriterion(l config.Lane) string {
	desc := l.EffectiveDescription()
	tags := strings.Join(l.Tags, ", ")
	switch {
	case desc != "" && tags != "":
		return fmt.Sprintf("%s: %s Examples: %s", l.Name, desc, tags)
	case desc != "":
		return fmt.Sprintf("%s: %s", l.Name, desc)
	case tags != "":
		return fmt.Sprintf("%s: %s", l.Name, tags)
	default:
		return l.Name
	}
}

func systemOneModelAlias(activeModel string) string {
	switch strings.TrimSpace(activeModel) {
	case "":
		return "system-one"
	case sysone.ModelJevAPI:
		return "jev-latest"
	default:
		return strings.TrimSpace(activeModel)
	}
}

func parseSystemOneResponse(body []byte) (systemOneResponse, error) {
	var raw rawSystemOneResponse
	if err := json.Unmarshal(body, &raw); err != nil {
		return systemOneResponse{}, err
	}

	// 1. Canonical TypeSafe /v1/systemone response: answers.lane.choice
	if len(raw.Answers) > 0 {
		ans, ok := raw.Answers[systemOneLaneQuestionKey]
		if !ok && len(raw.Answers) == 1 {
			for _, only := range raw.Answers {
				ans = only
				ok = true
			}
		}
		if ok && strings.TrimSpace(ans.Choice) != "" {
			conf := ans.Confidence
			if conf == 0 {
				conf = ans.AnswerConfidence
			}
			tags := ans.MatchedTags
			if len(tags) == 0 {
				tags = raw.MatchedTags
			}
			return systemOneResponse{
				Selected:    strings.TrimSpace(ans.Choice),
				Confidence:  conf,
				MatchedTags: tags,
			}, nil
		}
	}

	// 2. Legacy simple response: {"selected":"<lane_id>","confidence":0.92,"matched_tags":[...]}
	if strings.TrimSpace(raw.Selected) != "" {
		return systemOneResponse{
			Selected:    strings.TrimSpace(raw.Selected),
			Confidence:  raw.Confidence,
			MatchedTags: raw.MatchedTags,
		}, nil
	}

	return systemOneResponse{}, nil
}

func laneExists(lanes []config.Lane, id string) bool {
	_, ok := findLaneByID(lanes, id)
	return ok
}

func findLaneByID(lanes []config.Lane, id string) (config.Lane, bool) {
	if id == "" {
		return config.Lane{}, false
	}
	for _, l := range lanes {
		if l.ID == id {
			return l, true
		}
	}
	return config.Lane{}, false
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

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	if len(s) <= maxRunes {
		return s
	}
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i]
		}
		count++
	}
	return s
}

func isLoopbackHost(host string) bool {
	h := strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
