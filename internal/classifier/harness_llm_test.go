package classifier

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
)

func TestHarnessLLMClassifierRawJSONAndCommandArgs(t *testing.T) {
	cfg := config.Default()

	var gotBin string
	var gotArgs []string

	cls := NewHarnessLLMClassifier(config.LLMConfig{
		Harness:   "antigravity",
		Model:     "gemini-4-hydrogen",
		Effort:    "low",
		TimeoutMS: 2000,
	})
	cls.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		gotBin = name
		gotArgs = append([]string(nil), args...)
		return []byte(`{"lane":"hard","matched_tags":["architecture","concurrency"]}`), nil
	}

	res, err := cls.Classify(context.Background(), ClassifyRequest{
		Prompt: "Redesign the distributed locking protocol",
	}, cfg.Lanes, cfg.DefaultLane)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if res.ClassifierUsed != "llm" || res.LaneID != "hard" || res.FallbackReason != "" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !reflect.DeepEqual(res.MatchedTags, []string{"architecture", "concurrency"}) {
		t.Fatalf("MatchedTags = %v, want [architecture concurrency]", res.MatchedTags)
	}
	if gotBin != "agy" {
		t.Fatalf("binary = %q, want agy", gotBin)
	}
	// Verify: agy -p --model gemini-4-hydrogen --effort low --output-format json "<prompt>"
	if len(gotArgs) != 8 {
		t.Fatalf("len(args) = %d, got %v", len(gotArgs), gotArgs)
	}
	wantPrefix := []string{"-p", "--model", "gemini-4-hydrogen", "--effort", "low", "--output-format", "json"}
	if !reflect.DeepEqual(gotArgs[:7], wantPrefix) {
		t.Fatalf("args[:7] = %v, want %v", gotArgs[:7], wantPrefix)
	}
	promptArg := gotArgs[7]
	if !strings.Contains(promptArg, "hard") || !strings.Contains(promptArg, "everyday") || !strings.Contains(promptArg, "quick") || !strings.Contains(promptArg, "Redesign the distributed locking protocol") {
		t.Fatalf("prompt missing lanes or user prompt: %s", promptArg)
	}
}

func TestHarnessLLMClassifierCLIEnvelopeParsing(t *testing.T) {
	cfg := config.Default()

	tests := []struct {
		name      string
		harnessID string
		wantBin   string
		effort    string
		output    string
		wantLane  string
		wantTags  []string
	}{
		{
			name:      "claude_code_json_envelope",
			harnessID: "claude-code",
			wantBin:   "claude",
			effort:    "",
			output:    `{"type":"result","subtype":"success","is_error":false,"result":"{\"lane\":\"quick\",\"matched_tags\":[\"docs\",\"summarize\"]}"}`,
			wantLane:  "quick",
			wantTags:  []string{"docs", "summarize"},
		},
		{
			name:      "antigravity_nested_envelope_with_markdown_fence",
			harnessID: "antigravity",
			wantBin:   "agy",
			effort:    "low",
			output:    "{\"status\":\"SUCCESS\",\"command\":{\"data\":{\"response\":\"Here is the result:\\n```json\\n{\\\"lane\\\":\\\"everyday\\\",\\\"matched_tags\\\":[\\\"refactor\\\",\\\"tests\\\"]}\\n```\"}}}",
			wantLane:  "everyday",
			wantTags:  []string{"refactor", "tests"},
		},
		{
			name:      "prose_wrapped_raw_json",
			harnessID: "claude-code",
			wantBin:   "claude",
			effort:    "low",
			output:    `Sure! Classification: {"lane":"hard","matched_tags":["root-cause"]}`,
			wantLane:  "hard",
			wantTags:  []string{"root-cause"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotBin string
			cls := NewHarnessLLMClassifier(config.LLMConfig{
				Harness:   tc.harnessID,
				Model:     "haiku",
				Effort:    tc.effort,
				TimeoutMS: 2000,
			})
			cls.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				gotBin = name
				return []byte(tc.output), nil
			}

			res, err := cls.Classify(context.Background(), ClassifyRequest{
				Prompt: "ambiguous task",
			}, cfg.Lanes, cfg.DefaultLane)
			if err != nil {
				t.Fatalf("Classify: %v", err)
			}
			if gotBin != tc.wantBin {
				t.Fatalf("binary = %q, want %q", gotBin, tc.wantBin)
			}
			if res.ClassifierUsed != "llm" || res.LaneID != tc.wantLane {
				t.Fatalf("got (%q, %q, fallback=%q), want (llm, %q)", res.ClassifierUsed, res.LaneID, res.FallbackReason, tc.wantLane)
			}
			if !reflect.DeepEqual(res.MatchedTags, tc.wantTags) {
				t.Fatalf("MatchedTags = %v, want %v", res.MatchedTags, tc.wantTags)
			}
		})
	}
}

func TestHarnessLLMClassifierDegradationCases(t *testing.T) {
	cfg := config.Default()

	t.Run("malformed_output_degrades", func(t *testing.T) {
		cls := NewHarnessLLMClassifier(config.LLMConfig{
			Harness:   "antigravity",
			Model:     "gemini-4-hydrogen",
			TimeoutMS: 1000,
		})
		cls.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return []byte("I cannot output JSON right now sorry!"), nil
		}

		res, err := cls.Classify(context.Background(), ClassifyRequest{
			Prompt: "Debug deadlock in worker pool",
		}, cfg.Lanes, cfg.DefaultLane)
		if err != nil {
			t.Fatalf("expected degradation without error, got %v", err)
		}
		if res.ClassifierUsed != "deterministic" || res.LaneID != "hard" || res.FallbackReason == "" {
			t.Fatalf("unexpected degradation result: %+v", res)
		}
	})

	t.Run("timeout_degrades", func(t *testing.T) {
		cls := NewHarnessLLMClassifier(config.LLMConfig{
			Harness:   "claude-code",
			Model:     "haiku",
			TimeoutMS: 80,
		})
		cls.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			select {
			case <-time.After(500 * time.Millisecond):
				return []byte(`{"lane":"quick","matched_tags":[]}`), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}

		res, err := cls.Classify(context.Background(), ClassifyRequest{
			Prompt: "Refactor API middleware and add unit test",
		}, cfg.Lanes, cfg.DefaultLane)
		if err != nil {
			t.Fatalf("expected degradation without error, got %v", err)
		}
		if res.ClassifierUsed != "deterministic" || res.LaneID != "everyday" {
			t.Fatalf("unexpected timeout degradation result: %+v", res)
		}
		if !strings.Contains(strings.ToLower(res.FallbackReason), "timed out") {
			t.Fatalf("expected timeout FallbackReason, got %q", res.FallbackReason)
		}
	})

	t.Run("unknown_lane_degrades", func(t *testing.T) {
		cls := NewHarnessLLMClassifier(config.LLMConfig{
			Harness:   "antigravity",
			Model:     "gemini-4-hydrogen",
			TimeoutMS: 1000,
		})
		cls.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return []byte(`{"lane":"super-duper-nonexistent","matched_tags":["debug"]}`), nil
		}

		res, err := cls.Classify(context.Background(), ClassifyRequest{
			Prompt: "Summarize readme typo",
		}, cfg.Lanes, cfg.DefaultLane)
		if err != nil {
			t.Fatalf("expected degradation without error, got %v", err)
		}
		if res.ClassifierUsed != "deterministic" || res.LaneID != "quick" {
			t.Fatalf("unexpected unknown lane degradation result: %+v", res)
		}
		if !strings.Contains(res.FallbackReason, "unknown lane") {
			t.Fatalf("expected unknown lane FallbackReason, got %q", res.FallbackReason)
		}
	})

	t.Run("exec_error_degrades", func(t *testing.T) {
		cls := NewHarnessLLMClassifier(config.LLMConfig{
			Harness:   "antigravity",
			Model:     "gemini-4-hydrogen",
			TimeoutMS: 1000,
		})
		cls.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return nil, errors.New("exit status 1: auth expired")
		}

		res, err := cls.Classify(context.Background(), ClassifyRequest{
			Prompt: "Fix bugfix in component",
		}, cfg.Lanes, cfg.DefaultLane)
		if err != nil {
			t.Fatalf("expected degradation without error, got %v", err)
		}
		if res.ClassifierUsed != "deterministic" || res.LaneID != "everyday" || res.FallbackReason == "" {
			t.Fatalf("unexpected exec error degradation result: %+v", res)
		}
	})

	t.Run("explicit_lane_bypasses_llm", func(t *testing.T) {
		called := false
		cls := NewHarnessLLMClassifier(config.LLMConfig{
			Harness:   "antigravity",
			Model:     "gemini-4-hydrogen",
			TimeoutMS: 1000,
		})
		cls.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			called = true
			return nil, errors.New("should not be called")
		}

		res, err := cls.Classify(context.Background(), ClassifyRequest{
			Prompt:       "anything",
			ExplicitLane: "hard",
		}, cfg.Lanes, cfg.DefaultLane)
		if err != nil {
			t.Fatalf("Classify: %v", err)
		}
		if called || res.ClassifierUsed != "explicit" || res.LaneID != "hard" {
			t.Fatalf("expected explicit bypass without calling LLM, called=%v res=%+v", called, res)
		}
	})
}

func TestBuildLLMPromptLaneDescriptions(t *testing.T) {
	prompt := buildLLMPrompt(ClassifyRequest{Prompt: "Say hello world"}, []config.Lane{
		{ID: "quick", Name: "Quick"},
		{ID: "ops", Name: "Ops", Description: "Deploys."},
		{ID: "bare", Name: "Bare"},
	})
	for _, want := range []string{
		laneInstructions,
		fmt.Sprintf("description: %q", config.DefaultDescriptionForLane("quick")),
		`description: "Deploys."`,
		`- id: "bare" | name: "Bare" | tags: []`,
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestHarnessLLMClassifierCodexCommandAndParsing(t *testing.T) {
	cfg := config.Default()

	t.Run("codex_with_effort", func(t *testing.T) {
		var gotBin string
		var gotArgs []string

		cls := NewHarnessLLMClassifier(config.LLMConfig{
			Harness:   "codex",
			Model:     "gpt-6-luna",
			Effort:    "low",
			TimeoutMS: 2000,
		})
		cls.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			gotBin = name
			gotArgs = append([]string(nil), args...)
			return []byte(`{"lane":"hard","matched_tags":["concurrency","deadlock"]}`), nil
		}

		res, err := cls.Classify(context.Background(), ClassifyRequest{
			Prompt: "Investigate mutex deadlock across workers",
		}, cfg.Lanes, cfg.DefaultLane)
		if err != nil {
			t.Fatalf("Classify: %v", err)
		}
		if res.ClassifierUsed != "llm" || res.LaneID != "hard" || res.FallbackReason != "" {
			t.Fatalf("unexpected result: %+v", res)
		}
		if !reflect.DeepEqual(res.MatchedTags, []string{"concurrency", "deadlock"}) {
			t.Fatalf("MatchedTags = %v, want [concurrency deadlock]", res.MatchedTags)
		}
		if gotBin != "codex" {
			t.Fatalf("binary = %q, want codex", gotBin)
		}
		wantPrefix := []string{
			"exec", "--ephemeral", "--skip-git-repo-check", "-s", "read-only",
			"--model", "gpt-6-luna", "-c", "model_reasoning_effort=low",
		}
		if len(gotArgs) != len(wantPrefix)+1 {
			t.Fatalf("len(args) = %d, got %v", len(gotArgs), gotArgs)
		}
		if !reflect.DeepEqual(gotArgs[:len(wantPrefix)], wantPrefix) {
			t.Fatalf("args prefix = %v, want %v", gotArgs[:len(wantPrefix)], wantPrefix)
		}
		if !strings.Contains(gotArgs[len(wantPrefix)], "Investigate mutex deadlock across workers") {
			t.Fatalf("prompt arg missing task prompt: %q", gotArgs[len(wantPrefix)])
		}
	})

	t.Run("codex_without_effort", func(t *testing.T) {
		var gotArgs []string
		cls := NewHarnessLLMClassifier(config.LLMConfig{
			Harness:   "codex",
			Model:     "gpt-6-luna",
			Effort:    "",
			TimeoutMS: 2000,
		})
		cls.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			gotArgs = append([]string(nil), args...)
			return []byte("```json\n{\"lane\":\"quick\",\"matched_tags\":[\"docs\"]}\n```"), nil
		}

		res, err := cls.Classify(context.Background(), ClassifyRequest{
			Prompt: "Fix typo in docs",
		}, cfg.Lanes, cfg.DefaultLane)
		if err != nil {
			t.Fatalf("Classify: %v", err)
		}
		if res.ClassifierUsed != "llm" || res.LaneID != "quick" {
			t.Fatalf("unexpected result: %+v", res)
		}
		wantPrefix := []string{
			"exec", "--ephemeral", "--skip-git-repo-check", "-s", "read-only",
			"--model", "gpt-6-luna",
		}
		if len(gotArgs) != len(wantPrefix)+1 || !reflect.DeepEqual(gotArgs[:len(wantPrefix)], wantPrefix) {
			t.Fatalf("args = %v, want prefix %v + prompt", gotArgs, wantPrefix)
		}
	})

	t.Run("codex_banner_prompt_echo_and_jsonl_envelope", func(t *testing.T) {
		outputs := []struct {
			name     string
			raw      string
			wantLane string
			wantTags []string
		}{
			{
				name: "banner_and_prompt_placeholder_before_answer",
				raw: strings.Join([]string{
					"OpenAI Codex v0.179.0",
					`Respond with ONLY: {"lane":"<id>","matched_tags":["<tag1>","<tag2>"]}`,
					`{"lane":"everyday","matched_tags":["refactor","tests"]}`,
				}, "\n"),
				wantLane: "everyday",
				wantTags: []string{"refactor", "tests"},
			},
			{
				name: "codex_jsonl_item_completed_envelope",
				raw: strings.Join([]string{
					`{"type":"thread.started","thread_id":"t1"}`,
					`{"type":"item.completed","item":{"id":"i1","type":"agent_message","text":"{\"lane\":\"hard\",\"matched_tags\":[\"architecture\"]}"}}`,
				}, "\n"),
				wantLane: "hard",
				wantTags: []string{"architecture"},
			},
		}

		for _, tc := range outputs {
			t.Run(tc.name, func(t *testing.T) {
				cls := NewHarnessLLMClassifier(config.LLMConfig{
					Harness:   "codex",
					Model:     "gpt-6-luna",
					Effort:    "low",
					TimeoutMS: 2000,
				})
				cls.ExecCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
					return []byte(tc.raw), nil
				}
				res, err := cls.Classify(context.Background(), ClassifyRequest{Prompt: "task"}, cfg.Lanes, cfg.DefaultLane)
				if err != nil {
					t.Fatalf("Classify: %v", err)
				}
				if res.ClassifierUsed != "llm" || res.LaneID != tc.wantLane || !reflect.DeepEqual(res.MatchedTags, tc.wantTags) {
					t.Fatalf("got (%s, %s, %v), want (llm, %s, %v)", res.ClassifierUsed, res.LaneID, res.MatchedTags, tc.wantLane, tc.wantTags)
				}
			})
		}
	})
}
