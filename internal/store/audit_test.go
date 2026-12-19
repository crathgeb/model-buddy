package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestAuditPathsAndMissingFile(t *testing.T) {
	cfgHome := filepath.Join(t.TempDir(), "xdg-cfg")
	stateHome := filepath.Join(t.TempDir(), "xdg-state")
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_STATE_HOME", stateHome)

	p := DefaultPaths()
	if got, want := p.AuditFile(), filepath.Join(stateHome, "model-buddy", "audit.jsonl"); got != want {
		t.Errorf("AuditFile() = %q, want %q", got, want)
	}
	if got, want := p.AuditLockFile(), filepath.Join(stateHome, "model-buddy", "audit.lock"); got != want {
		t.Errorf("AuditLockFile() = %q, want %q", got, want)
	}

	st := NewAuditStore(p)
	res, err := st.List(AuditFilter{})
	if err != nil {
		t.Fatalf("List on missing file: %v", err)
	}
	if len(res.Entries) != 0 || res.Total != 0 || res.Filtered != 0 {
		t.Fatalf("expected empty result on missing file, got %+v", res)
	}
	if res.Summary.ByHarness == nil || res.Summary.ByLane == nil {
		t.Fatalf("expected initialized summary maps, got %+v", res.Summary)
	}
}

func TestAuditStoreAppendListFiltersSummaryAndTruncation(t *testing.T) {
	base := t.TempDir()
	paths := Paths{ConfigDir: filepath.Join(base, "cfg"), StateDir: filepath.Join(base, "state")}

	t0 := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	now := t0
	st := NewAuditStore(paths)
	st.Now = func() time.Time { return now }

	// Entry 1: normal primary pick with long UTF-8 prompt (> 2000 runes).
	longPrompt := strings.Repeat("α", MaxAuditPromptRunes+150)
	e1, err := st.Append(AuditEntry{
		DurationMS:  4,
		Prompt:      longPrompt,
		QuotaPolicy: "smart",
		Lane:        "hard",
		LaneName:    "Hard / Deep Work",
		Classifier:  "deterministic",
		MatchedTags: []string{"architecture", "debug"},
		Harness:     "claude-code",
		Model:       "opus",
		Effort:      "high",
		QuotaPool:   "claude-main",
		Reason:      "Selected primary choice Claude Code · Claude Opus (Plenty of room).",
		PoolSnapshot: &AuditPoolSnapshot{
			PoolID:          "claude-main",
			PoolLabel:       "Claude Code Pool",
			WeeklyUsedPct:   30,
			EffectiveWeekly: 30,
			Burst5hPct:      10,
			DaysLeft:        4.0,
			Pace:            0.70,
			Level:           "cool",
			Label:           "Plenty of room",
			Source:          "claude-statusline",
		},
	})
	if err != nil {
		t.Fatalf("Append e1: %v", err)
	}
	if !strings.HasPrefix(e1.ID, "aud_") {
		t.Errorf("expected aud_ prefix, got %q", e1.ID)
	}
	if !e1.PromptTruncated {
		t.Errorf("expected PromptTruncated=true for >2000 rune prompt")
	}
	if got := utf8.RuneCountInString(e1.Prompt); got != MaxAuditPromptRunes {
		t.Errorf("truncated prompt rune count = %d, want %d", got, MaxAuditPromptRunes)
	}
	if !utf8.ValidString(e1.Prompt) {
		t.Errorf("truncated prompt is not valid UTF-8")
	}

	// Verify 0600 permissions on audit.jsonl.
	info, err := os.Stat(paths.AuditFile())
	if err != nil {
		t.Fatalf("stat audit.jsonl: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Errorf("audit.jsonl perm = %o, want 0600", perm)
	}

	// Entry 2: fallback pick (skipped #1).
	now = t0.Add(1 * time.Minute)
	e2, err := st.Append(AuditEntry{
		DurationMS:  7,
		Prompt:      "Refactor billing checkout handler and unit tests",
		QuotaPolicy: "smart",
		Lane:        "everyday",
		LaneName:    "Everyday Coding",
		Classifier:  "deterministic",
		MatchedTags: []string{"refactor", "unit test"},
		Harness:     "antigravity",
		Model:       "gemini-4-carbon",
		Effort:      "medium",
		QuotaPool:   "agy-gemini",
		Reason:      "Stepped to fallback #2 because Claude Code was running hot.",
		Skipped: []AuditSkippedCandidate{
			{Rank: 1, Harness: "claude-code", Model: "sonnet", Effort: "medium", QuotaPool: "claude-main", Reason: "running hot"},
		},
	})
	if err != nil {
		t.Fatalf("Append e2: %v", err)
	}

	// Entry 3: error entry (no_eligible_fallback).
	now = t0.Add(2 * time.Minute)
	e3, err := st.Append(AuditEntry{
		DurationMS:  2,
		Prompt:      "Quick grep for config",
		QuotaPolicy: "smart",
		Lane:        "quick",
		LaneName:    "Quick & Light",
		Classifier:  "deterministic",
		MatchedTags: []string{"grep"},
		Error:       "no_eligible_fallback: all harnesses excluded",
	})
	if err != nil {
		t.Fatalf("Append e3: %v", err)
	}

	// Full list: newest first (e3, e2, e1).
	all, err := st.List(AuditFilter{})
	if err != nil {
		t.Fatalf("List all: %v", err)
	}
	if all.Total != 3 || all.Filtered != 3 || len(all.Entries) != 3 {
		t.Fatalf("unexpected counts: total=%d filtered=%d len=%d", all.Total, all.Filtered, len(all.Entries))
	}
	if all.Entries[0].ID != e3.ID || all.Entries[1].ID != e2.ID || all.Entries[2].ID != e1.ID {
		t.Fatalf("expected newest-first order [%s, %s, %s], got [%s, %s, %s]",
			e3.ID, e2.ID, e1.ID, all.Entries[0].ID, all.Entries[1].ID, all.Entries[2].ID)
	}

	// Summary verification.
	if all.Summary.ByHarness["claude-code"] != 1 || all.Summary.ByHarness["antigravity"] != 1 || len(all.Summary.ByHarness) != 2 {
		t.Errorf("unexpected ByHarness summary: %+v", all.Summary.ByHarness)
	}
	if all.Summary.ByLane["hard"] != 1 || all.Summary.ByLane["everyday"] != 1 || all.Summary.ByLane["quick"] != 1 {
		t.Errorf("unexpected ByLane summary: %+v", all.Summary.ByLane)
	}
	if all.Summary.Fallbacks != 1 || all.Summary.Errors != 1 {
		t.Errorf("unexpected Fallbacks=%d Errors=%d, want 1 and 1", all.Summary.Fallbacks, all.Summary.Errors)
	}

	// Filter by lane.
	byLane, err := st.List(AuditFilter{Lane: "everyday"})
	if err != nil {
		t.Fatalf("List by lane: %v", err)
	}
	if byLane.Total != 3 || byLane.Filtered != 1 || len(byLane.Entries) != 1 || byLane.Entries[0].ID != e2.ID {
		t.Fatalf("unexpected lane filter result: %+v", byLane)
	}

	// Filter by harness.
	byHarness, err := st.List(AuditFilter{Harness: "claude-code"})
	if err != nil {
		t.Fatalf("List by harness: %v", err)
	}
	if byHarness.Filtered != 1 || len(byHarness.Entries) != 1 || byHarness.Entries[0].ID != e1.ID {
		t.Fatalf("unexpected harness filter result: %+v", byHarness)
	}

	// Filter by query (case-insensitive across prompt, reason, model, tags).
	byTag, err := st.List(AuditFilter{Query: "UNIT TEST"})
	if err != nil {
		t.Fatalf("List by query tag: %v", err)
	}
	if byTag.Filtered != 1 || byTag.Entries[0].ID != e2.ID {
		t.Fatalf("expected query 'UNIT TEST' to match e2, got %+v", byTag)
	}

	byModel, err := st.List(AuditFilter{Query: "OPUS"})
	if err != nil {
		t.Fatalf("List by query model: %v", err)
	}
	if byModel.Filtered != 1 || byModel.Entries[0].ID != e1.ID {
		t.Fatalf("expected query 'OPUS' to match e1, got %+v", byModel)
	}

	// Limit respected while Filtered reports total matching entries.
	limited, err := st.List(AuditFilter{Limit: 2})
	if err != nil {
		t.Fatalf("List limit 2: %v", err)
	}
	if limited.Total != 3 || limited.Filtered != 3 || len(limited.Entries) != 2 {
		t.Fatalf("expected total=3 filtered=3 len=2, got total=%d filtered=%d len=%d",
			limited.Total, limited.Filtered, len(limited.Entries))
	}
	if limited.Entries[0].ID != e3.ID || limited.Entries[1].ID != e2.ID {
		t.Fatalf("expected 2 newest entries, got %+v", limited.Entries)
	}
}

func TestAuditStoreCapTrimmingAndMalformedResilience(t *testing.T) {
	base := t.TempDir()
	paths := Paths{ConfigDir: filepath.Join(base, "cfg"), StateDir: filepath.Join(base, "state")}

	st := NewAuditStore(paths)
	st.MaxEntries = 5

	// Pre-seed with corrupt JSONL lines before valid appends.
	if err := os.MkdirAll(paths.StateDir, DirPerm); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	corrupt := "not-json-at-all\n{\"id\":\"partial\n"
	if err := os.WriteFile(paths.AuditFile(), []byte(corrupt), FilePerm); err != nil {
		t.Fatalf("seed corrupt: %v", err)
	}

	// Reading only corrupt lines returns empty list without error.
	res, err := st.List(AuditFilter{})
	if err != nil {
		t.Fatalf("List on corrupt-only file: %v", err)
	}
	if res.Total != 0 || len(res.Entries) != 0 {
		t.Fatalf("expected 0 valid entries, got %+v", res)
	}

	// Append 8 valid entries with MaxEntries=5 -> newest 5 retained, corrupt lines trimmed away.
	for i := 1; i <= 8; i++ {
		_, err := st.Append(AuditEntry{
			Prompt:  fmt.Sprintf("task-%d", i),
			Lane:    "hard",
			Harness: "claude-code",
			Model:   "opus",
		})
		if err != nil {
			t.Fatalf("Append #%d: %v", i, err)
		}
	}

	after, err := st.List(AuditFilter{})
	if err != nil {
		t.Fatalf("List after cap trim: %v", err)
	}
	if after.Total != 5 || len(after.Entries) != 5 {
		t.Fatalf("expected 5 retained entries, got total=%d len=%d", after.Total, len(after.Entries))
	}
	// Newest first: task-8 down to task-4.
	for i, wantNum := range []int{8, 7, 6, 5, 4} {
		wantPrompt := fmt.Sprintf("task-%d", wantNum)
		if after.Entries[i].Prompt != wantPrompt {
			t.Errorf("entry[%d].Prompt = %q, want %q", i, after.Entries[i].Prompt, wantPrompt)
		}
	}

	// Clear removes all entries atomically.
	if err := st.Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	cleared, err := st.List(AuditFilter{})
	if err != nil {
		t.Fatalf("List after Clear: %v", err)
	}
	if cleared.Total != 0 || len(cleared.Entries) != 0 {
		t.Fatalf("expected 0 entries after Clear, got %+v", cleared)
	}
}

func TestAuditStoreConcurrentAppendsUnderFlock(t *testing.T) {
	base := t.TempDir()
	paths := Paths{ConfigDir: filepath.Join(base, "cfg"), StateDir: filepath.Join(base, "state")}

	st := NewAuditStore(paths)
	st.MaxEntries = 50

	const workers = 24
	var wg sync.WaitGroup
	errs := make([]error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := st.Append(AuditEntry{
				Prompt:  fmt.Sprintf("concurrent-task-%02d", idx),
				Lane:    "everyday",
				Harness: "antigravity",
				Model:   "gemini-4-carbon",
			})
			errs[idx] = err
		}(i)
	}

	// Also run concurrent readers during writes to verify flock safety under -race.
	for r := 0; r < 6; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				if _, err := st.List(AuditFilter{Limit: 20}); err != nil {
					t.Errorf("concurrent List failed: %v", err)
				}
			}
		}()
	}

	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d Append failed: %v", i, err)
		}
	}

	res, err := st.List(AuditFilter{Limit: 100})
	if err != nil {
		t.Fatalf("final List: %v", err)
	}
	if res.Total != workers || len(res.Entries) != workers {
		t.Fatalf("expected %d persisted entries without loss/corruption, got total=%d len=%d",
			workers, res.Total, len(res.Entries))
	}

	seen := make(map[string]bool, workers)
	for _, e := range res.Entries {
		if seen[e.Prompt] {
			t.Errorf("duplicate prompt %q", e.Prompt)
		}
		seen[e.Prompt] = true
	}
}
