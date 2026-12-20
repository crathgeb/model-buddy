package classifier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
)

const defaultLLMTimeoutMS = 4000

// HarnessLLMClassifier invokes a fast harness model non-interactively
// (agy -p / claude -p --output-format json / codex exec) to classify ambiguous prompts.
// Any error, timeout, malformed output, or unknown lane ID degrades cleanly
// to FastRulesClassifier with FallbackReason populated.
type HarnessLLMClassifier struct {
	Config   config.LLMConfig
	Fallback *FastRulesClassifier
	ExecCmd  func(ctx context.Context, name string, args ...string) ([]byte, error)
}

// NewHarnessLLMClassifier creates a HarnessLLMClassifier backed by cfg.
func NewHarnessLLMClassifier(cfg config.LLMConfig) *HarnessLLMClassifier {
	return &HarnessLLMClassifier{
		Config:   cfg,
		Fallback: NewFastRulesClassifier(),
		ExecCmd:  defaultExecCmd,
	}
}

func defaultExecCmd(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return stdout.Bytes(), fmt.Errorf("%w: %s", err, errMsg)
		}
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}

func (h *HarnessLLMClassifier) fallbackClassifier() *FastRulesClassifier {
	if h.Fallback != nil {
		return h.Fallback
	}
	return NewFastRulesClassifier()
}

func (h *HarnessLLMClassifier) execFn() func(ctx context.Context, name string, args ...string) ([]byte, error) {
	if h.ExecCmd != nil {
		return h.ExecCmd
	}
	return defaultExecCmd
}

func (h *HarnessLLMClassifier) timeout() (time.Duration, int) {
	ms := h.Config.TimeoutMS
	if ms <= 0 {
		ms = defaultLLMTimeoutMS
	}
	return time.Duration(ms) * time.Millisecond, ms
}

// Classify invokes the configured fast harness LLM and falls back to FastRulesClassifier on any failure.
func (h *HarnessLLMClassifier) Classify(ctx context.Context, req ClassifyRequest, lanes []config.Lane, defaultLane string) (ClassifyResult, error) {
	if len(lanes) == 0 {
		return ClassifyResult{}, errors.New("no routing lanes configured")
	}

	// Explicit --lane always bypasses non-deterministic classifiers.
	if strings.TrimSpace(req.ExplicitLane) != "" {
		return h.fallbackClassifier().Classify(ctx, req, lanes, defaultLane)
	}

	promptText := buildLLMPrompt(req, lanes)
	binary, args, err := buildLLMCommand(h.Config, promptText)
	if err != nil {
		return h.degrade(ctx, req, lanes, defaultLane, err.Error())
	}

	timeout, timeoutMS := h.timeout()
	tCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	raw, execErr := h.execFn()(tCtx, binary, args...)
	if execErr != nil {
		if errors.Is(execErr, context.DeadlineExceeded) || errors.Is(tCtx.Err(), context.DeadlineExceeded) {
			return h.degrade(ctx, req, lanes, defaultLane, fmt.Sprintf("llm classifier timed out after %dms", timeoutMS))
		}
		return h.degrade(ctx, req, lanes, defaultLane, fmt.Sprintf("llm classifier (%s) failed: %v", h.Config.Harness, execErr))
	}

	parsed, parseErr := parseLLMClassification(raw)
	if parseErr != nil {
		return h.degrade(ctx, req, lanes, defaultLane, fmt.Sprintf("llm classifier returned invalid output: %v", parseErr))
	}

	selected := strings.TrimSpace(parsed.Lane)
	if !laneExists(lanes, selected) {
		return h.degrade(ctx, req, lanes, defaultLane, fmt.Sprintf("llm classifier returned unknown lane %q", selected))
	}

	return ClassifyResult{
		LaneID:         selected,
		MatchedTags:    normalizeMatchedTags(parsed.MatchedTags),
		ClassifierUsed: "llm",
	}, nil
}

func (h *HarnessLLMClassifier) degrade(ctx context.Context, req ClassifyRequest, lanes []config.Lane, defaultLane, reason string) (ClassifyResult, error) {
	res, err := h.fallbackClassifier().Classify(ctx, req, lanes, defaultLane)
	if err != nil {
		return ClassifyResult{}, err
	}
	res.ClassifierUsed = "deterministic"
	res.FallbackReason = reason
	return res, nil
}

func buildLLMCommand(cfg config.LLMConfig, prompt string) (string, []string, error) {
	harnessID := strings.TrimSpace(cfg.Harness)
	model := strings.TrimSpace(cfg.Model)
	effort := strings.TrimSpace(cfg.Effort)

	if harnessID == "" {
		return "", nil, errors.New("llm classifier harness not configured")
	}
	if model == "" {
		return "", nil, errors.New("llm classifier model not configured")
	}

	switch harnessID {
	case "antigravity":
		args := []string{"-p", "--model", model}
		if effort != "" {
			args = append(args, "--effort", effort)
		}
		args = append(args, "--output-format", "json", prompt)
		return "agy", args, nil
	case "claude-code":
		args := []string{"-p", "--model", model}
		if effort != "" {
			args = append(args, "--effort", effort)
		}
		args = append(args, "--output-format", "json", prompt)
		return "claude", args, nil
	case "codex":
		args := []string{"exec", "--ephemeral", "--skip-git-repo-check", "-s", "read-only", "--model", model}
		if effort != "" {
			args = append(args, "-c", "model_reasoning_effort="+effort)
		}
		args = append(args, prompt)
		return "codex", args, nil
	default:
		return "", nil, fmt.Errorf("llm classifier unsupported harness %q", harnessID)
	}
}

func buildLLMPrompt(req ClassifyRequest, lanes []config.Lane) string {
	var b strings.Builder
	b.WriteString("Classify the following software engineering task into exactly one routing lane.\n")
	b.WriteString(laneInstructions + "\n")
	b.WriteString("Available lanes:\n")
	for _, l := range lanes {
		fmt.Fprintf(&b, "- id: %q | name: %q", l.ID, l.Name)
		if desc := l.EffectiveDescription(); desc != "" {
			fmt.Fprintf(&b, " | description: %q", desc)
		}
		fmt.Fprintf(&b, " | tags: [%s]\n", strings.Join(l.Tags, ", "))
	}
	b.WriteString("\nTask prompt:\n")
	b.WriteString(req.Prompt)
	if len(req.ExplicitTags) > 0 {
		b.WriteString("\nExplicit tags: ")
		b.WriteString(strings.Join(req.ExplicitTags, ", "))
	}
	b.WriteString("\n\nRespond with ONLY a single strict JSON object matching this exact schema (no markdown, no explanation):\n")
	b.WriteString(`{"lane":"<id>","matched_tags":["<tag1>","<tag2>"]}`)
	return b.String()
}

type llmClassificationPayload struct {
	Lane        string   `json:"lane"`
	MatchedTags []string `json:"matched_tags"`
}

var envelopeKeys = []string{
	"result",
	"response",
	"output",
	"item",
	"text",
	"content",
	"message",
	"data",
	"command",
}

// parseLLMClassification extracts the first valid {"lane":"...","matched_tags":[...]}
// JSON object from raw CLI output, supporting direct JSON, markdown-fenced JSON,
// and structured CLI JSON envelopes (such as claude -p --output-format json and
// agy -p --output-format json).
func parseLLMClassification(raw []byte) (llmClassificationPayload, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return llmClassificationPayload{}, errors.New("empty response")
	}

	if parsed, ok := extractClassificationFromText(trimmed, 0); ok {
		return parsed, nil
	}
	return llmClassificationPayload{}, errors.New("no valid {\"lane\":...} JSON object found")
}

func extractClassificationFromText(text string, depth int) (llmClassificationPayload, bool) {
	if depth > 6 {
		return llmClassificationPayload{}, false
	}

	// Scan for every '{' and attempt to decode a single JSON object starting there.
	for i := 0; i < len(text); i++ {
		if text[i] != '{' {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(text[i:]))
		var obj map[string]any
		if err := dec.Decode(&obj); err != nil || len(obj) == 0 {
			continue
		}
		if parsed, ok := extractClassificationFromMap(obj, depth); ok {
			return parsed, true
		}
	}
	return llmClassificationPayload{}, false
}

func extractClassificationFromMap(obj map[string]any, depth int) (llmClassificationPayload, bool) {
	if depth > 6 || obj == nil {
		return llmClassificationPayload{}, false
	}

	// Direct {"lane": "...", "matched_tags": [...]} object.
	if rawLane, exists := obj["lane"]; exists {
		if laneStr, ok := rawLane.(string); ok {
			laneStr = strings.TrimSpace(laneStr)
			// Skip prompt schema placeholders such as "<id>" if a CLI echoes the prompt.
			if laneStr != "" && !(strings.HasPrefix(laneStr, "<") && strings.HasSuffix(laneStr, ">")) {
				return llmClassificationPayload{
					Lane:        laneStr,
					MatchedTags: extractStringSlice(obj["matched_tags"]),
				}, true
			}
		}
	}

	// If a CLI envelope explicitly signals an error, do not treat error text as classification.
	if isErr, ok := obj["is_error"].(bool); ok && isErr {
		return llmClassificationPayload{}, false
	}

	// Unwrap known CLI JSON envelope fields recursively.
	for _, key := range envelopeKeys {
		val, exists := obj[key]
		if !exists || val == nil {
			continue
		}
		if parsed, ok := extractClassificationFromAny(val, depth+1); ok {
			return parsed, true
		}
	}

	return llmClassificationPayload{}, false
}

func extractClassificationFromAny(v any, depth int) (llmClassificationPayload, bool) {
	if depth > 6 || v == nil {
		return llmClassificationPayload{}, false
	}
	switch typed := v.(type) {
	case string:
		return extractClassificationFromText(typed, depth+1)
	case map[string]any:
		return extractClassificationFromMap(typed, depth+1)
	case []any:
		for _, item := range typed {
			if parsed, ok := extractClassificationFromAny(item, depth+1); ok {
				return parsed, true
			}
		}
	}
	return llmClassificationPayload{}, false
}

func extractStringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
