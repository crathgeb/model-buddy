package classifier

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/crathgeb/model-buddy/internal/config"
)

func TestFastRulesClassifierWordBoundaryAndVariants(t *testing.T) {
	cfg := config.Default()
	cls := NewFastRulesClassifier()
	ctx := context.Background()

	// "api" MUST NOT match inside "rapid".
	res, err := cls.Classify(ctx, ClassifyRequest{
		Prompt: "Build a rapid prototype quickly",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	for _, tag := range res.MatchedTags {
		if tag == "api" {
			t.Fatalf("word-boundary violation: 'api' matched inside 'rapid'")
		}
	}
	// Note "quick" also must NOT match inside "quickly" (word boundary)!
	if res.LaneID != "everyday" || len(res.MatchedTags) != 0 {
		t.Fatalf("expected default lane fallback (everyday, no matches), got lane=%q matched=%v", res.LaneID, res.MatchedTags)
	}

	// "api" SHOULD match as a standalone word.
	res, err = cls.Classify(ctx, ClassifyRequest{
		Prompt: "Implement the REST API endpoint for users",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if res.LaneID != "everyday" {
		t.Fatalf("got lane %q, want everyday (matched=%v)", res.LaneID, res.MatchedTags)
	}
	hasTag := func(tags []string, want string) bool {
		for _, tg := range tags {
			if tg == want {
				return true
			}
		}
		return false
	}
	if !hasTag(res.MatchedTags, "api") || !hasTag(res.MatchedTags, "implement") || !hasTag(res.MatchedTags, "endpoint") {
		t.Fatalf("expected api/implement/endpoint in matched_tags, got %v", res.MatchedTags)
	}

	// Multi-word & hyphen/space variant matching: "root cause" matches "root-cause", "race-condition" matches "race condition".
	res, err = cls.Classify(ctx, ClassifyRequest{
		Prompt: "Find the root cause of the race-condition in auth middleware",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if res.LaneID != "hard" {
		t.Fatalf("got lane %q, want hard (matched=%v)", res.LaneID, res.MatchedTags)
	}
	if !hasTag(res.MatchedTags, "root-cause") || !hasTag(res.MatchedTags, "race condition") {
		t.Fatalf("expected root-cause and race condition in matched_tags, got %v", res.MatchedTags)
	}
}

func TestFastRulesClassifierRicherDefaultTags(t *testing.T) {
	cfg := config.Default()
	cls := NewFastRulesClassifier()
	ctx := context.Background()

	tests := []struct {
		prompt   string
		wantLane string
	}{
		{"Investigate memory leak and profiling hotspot", "hard"},
		{"Write an RFC for the breaking change migration", "hard"},
		{"Add unit test coverage for the schema middleware", "everyday"},
		{"Refactor component cleanup and integration test", "everyday"},
		{"Update changelog and fix typo in readme docstring", "quick"},
		{"Give me a tldr and grep for the symbol", "quick"},
	}
	for _, tc := range tests {
		res, err := cls.Classify(ctx, ClassifyRequest{Prompt: tc.prompt}, cfg.Lanes, cfg.DefaultLane)
		if err != nil {
			t.Fatalf("Classify(%q): %v", tc.prompt, err)
		}
		if res.LaneID != tc.wantLane {
			t.Errorf("Classify(%q) = %q (matched=%v), want %q", tc.prompt, res.LaneID, res.MatchedTags, tc.wantLane)
		}
	}
}

func TestFastRulesClassifierWeightsTieBreakAndExplicitLane(t *testing.T) {
	cfg := config.Default()
	cls := NewFastRulesClassifier()
	ctx := context.Background()

	// Explicit --tags carries weight 2 vs prompt match weight 1:
	// Prompt has 1 everyday tag ("refactor"), explicit tags has 1 quick tag ("docs" => score 2 > 1).
	res, err := cls.Classify(ctx, ClassifyRequest{
		Prompt:       "refactor this module",
		ExplicitTags: []string{"docs"},
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if res.LaneID != "quick" {
		t.Fatalf("expected explicit tag weight 2 to beat prompt match weight 1: got %q", res.LaneID)
	}

	// Tie-breaking: 1 hard prompt tag ("debug") vs 1 everyday prompt tag ("refactor") -> earliest lane ("hard") wins.
	res, err = cls.Classify(ctx, ClassifyRequest{
		Prompt: "debug and refactor the handler",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if res.LaneID != "hard" {
		t.Fatalf("expected earliest lane 'hard' on tie, got %q", res.LaneID)
	}

	// Explicit --lane overrides prompt and tags.
	res, err = cls.Classify(ctx, ClassifyRequest{
		Prompt:       "debug deadlock race condition memory leak",
		ExplicitLane: "quick",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("Classify explicit lane: %v", err)
	}
	if res.LaneID != "quick" || res.ClassifierUsed != "explicit" {
		t.Fatalf("got (%q, %q), want (quick, explicit)", res.LaneID, res.ClassifierUsed)
	}

	// Unknown explicit --lane returns ErrUnknownLane.
	_, err = cls.Classify(ctx, ClassifyRequest{ExplicitLane: "nonexistent"}, cfg.Lanes, cfg.DefaultLane)
	if !errors.Is(err, ErrUnknownLane) {
		t.Fatalf("expected ErrUnknownLane, got %v", err)
	}

	// Non-deterministic classifier degrades cleanly to deterministic with FallbackReason.
	degrading := NewForConfig(config.ClassifierConfig{Mode: "system_one"})
	res, err = degrading.Classify(ctx, ClassifyRequest{Prompt: "debug deadlock"}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("degrading classify: %v", err)
	}
	if res.LaneID != "hard" || res.ClassifierUsed != "deterministic" || res.FallbackReason == "" {
		t.Fatalf("unexpected degrading result: %+v", res)
	}
}

func TestExplicitLaneTieredResolution(t *testing.T) {
	cfg := config.Default()
	ctx := context.Background()
	fast := NewFastRulesClassifier()
	classifiers := map[string]Classifier{
		"fast":       fast,
		"system_one": NewForConfig(config.ClassifierConfig{Mode: "system_one"}),
		"llm":        NewForConfig(config.ClassifierConfig{Mode: "llm"}),
		"degrading":  NewForConfig(config.ClassifierConfig{Mode: "bogus"}),
	}
	for name, cls := range classifiers {
		t.Run(name, func(t *testing.T) {
			// Exact ID, case-insensitive: no warning.
			res, err := cls.Classify(ctx, ClassifyRequest{ExplicitLane: " QUICK "}, cfg.Lanes, cfg.DefaultLane)
			if err != nil || res.LaneID != "quick" || res.ClassifierUsed != "explicit" || len(res.Warnings) != 0 {
				t.Fatalf("exact: %+v err=%v", res, err)
			}
			for kw, want := range map[string]string{"light": "quick", "trivial": "quick", "deep": "hard"} {
				res, err := cls.Classify(ctx, ClassifyRequest{ExplicitLane: kw}, cfg.Lanes, cfg.DefaultLane)
				if err != nil {
					t.Fatalf("%s: %v", kw, err)
				}
				if res.LaneID != want || res.ClassifierUsed != "explicit" || res.FallbackReason != "" {
					t.Fatalf("%s: got %+v want %s", kw, res, want)
				}
				if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "matched lane \""+want+"\" by keyword") ||
					!strings.Contains(res.Warnings[0], "(available: hard, everyday, quick)") {
					t.Fatalf("%s: bad warning %v", kw, res.Warnings)
				}
			}
			_, err = cls.Classify(ctx, ClassifyRequest{ExplicitLane: "nonexistent"}, cfg.Lanes, cfg.DefaultLane)
			if !errors.Is(err, ErrUnknownLane) || !strings.Contains(err.Error(), "available: hard, everyday, quick") {
				t.Fatalf("expected ErrUnknownLane with lanes, got %v", err)
			}
		})
	}
}

func TestExplicitLaneKeywordWeightsAndTies(t *testing.T) {
	lanes := []config.Lane{
		{ID: "a", Name: "Alpha", Tags: []string{"zeta"}, Description: "mentions omega"},
		{ID: "b", Name: "Omega Lane", Tags: []string{"zeta"}},
		{ID: "c", Name: "Gamma", Tags: []string{"omega"}},
	}
	cls := NewFastRulesClassifier()
	ctx := context.Background()
	// name (3) beats tag (2) and description (1).
	res, err := cls.Classify(ctx, ClassifyRequest{ExplicitLane: "omega"}, lanes, "a")
	if err != nil || res.LaneID != "b" {
		t.Fatalf("name weight: %+v %v", res, err)
	}
	// tag tie (a and b both 2) -> earliest in config order.
	res, err = cls.Classify(ctx, ClassifyRequest{ExplicitLane: "zeta"}, lanes, "a")
	if err != nil || res.LaneID != "a" {
		t.Fatalf("tie: %+v %v", res, err)
	}
	// word boundary: "ome" must not match.
	if _, err = cls.Classify(ctx, ClassifyRequest{ExplicitLane: "ome"}, lanes, "a"); !errors.Is(err, ErrUnknownLane) {
		t.Fatalf("expected no partial-word match, got %v", err)
	}
}
