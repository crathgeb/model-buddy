package classifier

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/store"
)

// ErrUnknownLane is returned when an explicit --lane does not exist in config.Lanes.
var ErrUnknownLane = errors.New("unknown lane")

// ClassifyRequest contains all inputs to task classification.
type ClassifyRequest struct {
	Prompt       string
	ExplicitLane string
	ExplicitTags []string
}

// ClassifyResult reports the chosen lane, matched tags, classifier used, and any fallback reason.
type ClassifyResult struct {
	LaneID         string   `json:"lane"`
	MatchedTags    []string `json:"matched_tags"`
	ClassifierUsed string   `json:"classifier"` // "explicit" | "deterministic" | "system_one" | "llm"
	FallbackReason string   `json:"classifier_fallback_reason,omitempty"`
	// Warnings are non-fatal notices (e.g. soft --lane keyword match) that
	// do not affect classifier_fallback_reason.
	Warnings []string `json:"warnings,omitempty"`
}

// Classifier maps a task prompt/tags/lane override to a configured routing lane.
type Classifier interface {
	Classify(ctx context.Context, req ClassifyRequest, lanes []config.Lane, defaultLane string) (ClassifyResult, error)
}

// FastRulesClassifier implements deterministic ~1ms tag matching per docs/spec.md §6.2.
type FastRulesClassifier struct{}

// NewFastRulesClassifier creates a FastRulesClassifier.
func NewFastRulesClassifier() *FastRulesClassifier {
	return &FastRulesClassifier{}
}

// Classify resolves ExplicitLane first, then scores lanes against ExplicitTags (weight 2)
// and Prompt (weight 1), breaking ties by earliest lane in config order, falling back to defaultLane.
func (f *FastRulesClassifier) Classify(_ context.Context, req ClassifyRequest, lanes []config.Lane, defaultLane string) (ClassifyResult, error) {
	if len(lanes) == 0 {
		return ClassifyResult{}, errors.New("no routing lanes configured")
	}

	// Explicit --lane bypasses all classifiers.
	if explicit := strings.TrimSpace(req.ExplicitLane); explicit != "" {
		return resolveExplicitLane(explicit, lanes)
	}

	promptLower := strings.ToLower(req.Prompt)
	explicitSet := make(map[string]bool, len(req.ExplicitTags))
	for _, t := range req.ExplicitTags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" {
			explicitSet[t] = true
		}
	}

	bestScore := 0
	bestLaneID := ""
	var bestMatched []string

	for _, lane := range lanes {
		score := 0
		var matched []string

		for _, rawTag := range lane.Tags {
			tag := strings.ToLower(strings.TrimSpace(rawTag))
			if tag == "" {
				continue
			}
			inExplicit := explicitSet[tag]
			inPrompt := matchesPromptTag(promptLower, tag)

			if inExplicit {
				score += 2
				matched = append(matched, tag)
			} else if inPrompt {
				score += 1
				matched = append(matched, tag)
			}
		}

		// Strictly greater so ties break by earliest lane in config.Lanes order.
		if score > bestScore {
			bestScore = score
			bestLaneID = lane.ID
			bestMatched = matched
		}
	}

	if bestScore == 0 {
		fallbackLane := strings.TrimSpace(defaultLane)
		if fallbackLane == "" {
			fallbackLane = lanes[0].ID
		}
		return ClassifyResult{
			LaneID:         fallbackLane,
			MatchedTags:    []string{},
			ClassifierUsed: "deterministic",
		}, nil
	}

	return ClassifyResult{
		LaneID:         bestLaneID,
		MatchedTags:    bestMatched,
		ClassifierUsed: "deterministic",
	}, nil
}

// NewForConfig returns the appropriate Classifier for cfg using default state paths,
// guaranteeing degradation to FastRulesClassifier when non-deterministic modes are
// unavailable, misconfigured, or fail.
func NewForConfig(cfg config.ClassifierConfig) Classifier {
	return NewForConfigWithPaths(cfg, store.DefaultPaths())
}

// NewForConfigWithPaths returns the appropriate Classifier for cfg using paths.
func NewForConfigWithPaths(cfg config.ClassifierConfig, paths store.Paths) Classifier {
	fast := NewFastRulesClassifier()
	switch strings.TrimSpace(cfg.Mode) {
	case "", "deterministic":
		return fast
	case "system_one":
		cls := NewSystemOneClassifier(cfg.SystemOne, paths)
		cls.Fallback = fast
		return cls
	case "llm":
		cls := NewHarnessLLMClassifier(cfg.LLM)
		cls.Fallback = fast
		return cls
	default:
		return &degradingClassifier{
			mode:     cfg.Mode,
			fallback: fast,
		}
	}
}

type degradingClassifier struct {
	mode     string
	fallback *FastRulesClassifier
}

func (d *degradingClassifier) Classify(ctx context.Context, req ClassifyRequest, lanes []config.Lane, defaultLane string) (ClassifyResult, error) {
	if strings.TrimSpace(req.ExplicitLane) != "" {
		return d.fallback.Classify(ctx, req, lanes, defaultLane)
	}
	res, err := d.fallback.Classify(ctx, req, lanes, defaultLane)
	if err != nil {
		return ClassifyResult{}, err
	}
	res.FallbackReason = fmt.Sprintf("%s classifier unavailable; fell back to deterministic fast rules", d.mode)
	return res, nil
}

func matchTagsForLane(req ClassifyRequest, lane config.Lane) []string {
	promptLower := strings.ToLower(req.Prompt)
	explicitSet := make(map[string]bool, len(req.ExplicitTags))
	for _, t := range req.ExplicitTags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" {
			explicitSet[t] = true
		}
	}

	matched := make([]string, 0)
	for _, rawTag := range lane.Tags {
		tag := strings.ToLower(strings.TrimSpace(rawTag))
		if tag == "" {
			continue
		}
		if explicitSet[tag] || matchesPromptTag(promptLower, tag) {
			matched = append(matched, tag)
		}
	}
	return matched
}

func matchesPromptTag(promptLower, tag string) bool {
	if promptLower == "" || tag == "" {
		return false
	}
	if isSingleWordAlphaNum(tag) {
		return matchASCIIWordBoundary(promptLower, tag)
	}
	// Multi-word or hyphenated tag: case-insensitive substring match including space/hyphen variants.
	if strings.Contains(promptLower, tag) {
		return true
	}
	if strings.Contains(tag, "-") {
		if strings.Contains(promptLower, strings.ReplaceAll(tag, "-", " ")) {
			return true
		}
	}
	if strings.Contains(tag, " ") {
		if strings.Contains(promptLower, strings.ReplaceAll(tag, " ", "-")) {
			return true
		}
	}
	return false
}

func isSingleWordAlphaNum(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func isASCIIWordChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func matchASCIIWordBoundary(text, word string) bool {
	offset := 0
	n := len(word)
	for offset <= len(text)-n {
		idx := strings.Index(text[offset:], word)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + n
		leftOK := start == 0 || !isASCIIWordChar(text[start-1])
		rightOK := end == len(text) || !isASCIIWordChar(text[end])
		if leftOK && rightOK {
			return true
		}
		offset = start + 1
	}
	return false
}

// resolveExplicitLane resolves an explicit --lane value: exact case-insensitive
// ID match first, then a soft keyword match against lane name (weight 3), tags
// (weight 2) and description (weight 1), ties broken by config order.
func resolveExplicitLane(explicit string, lanes []config.Lane) (ClassifyResult, error) {
	for _, lane := range lanes {
		if strings.EqualFold(lane.ID, explicit) {
			return ClassifyResult{LaneID: lane.ID, MatchedTags: []string{}, ClassifierUsed: "explicit"}, nil
		}
	}
	query := strings.ToLower(strings.Join(strings.Fields(explicit), " "))
	bestScore := 0
	bestID := ""
	for _, lane := range lanes {
		score := 0
		if matchesPromptTag(strings.ToLower(lane.Name), query) {
			score += 3
		}
		for _, tag := range lane.Tags {
			if matchesPromptTag(strings.ToLower(tag), query) {
				score += 2
				break
			}
		}
		if matchesPromptTag(strings.ToLower(lane.EffectiveDescription()), query) {
			score += 1
		}
		if score > bestScore {
			bestScore = score
			bestID = lane.ID
		}
	}
	ids := make([]string, 0, len(lanes))
	for _, lane := range lanes {
		ids = append(ids, lane.ID)
	}
	available := strings.Join(ids, ", ")
	if bestScore == 0 {
		return ClassifyResult{}, fmt.Errorf("%w: %q (available: %s)", ErrUnknownLane, explicit, available)
	}
	return ClassifyResult{
		LaneID:         bestID,
		MatchedTags:    []string{},
		ClassifierUsed: "explicit",
		Warnings: []string{fmt.Sprintf("unknown lane %q; matched lane %q by keyword (available: %s)",
			explicit, bestID, available)},
	}, nil
}
