package store

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// DefaultMaxAuditEntries bounds audit.jsonl retention so it never grows unbounded.
	DefaultMaxAuditEntries = 1000
	// DefaultAuditListLimit is the default number of entries returned by List when Limit <= 0.
	DefaultAuditListLimit = 100
	// MaxAuditPromptRunes caps persisted prompts at 2000 UTF-8 runes.
	MaxAuditPromptRunes = 2000
)

// AuditSkippedCandidate records a lane fallback skipped during a Pick() decision.
type AuditSkippedCandidate struct {
	Rank      int    `json:"rank"`
	Harness   string `json:"harness"`
	Model     string `json:"model"`
	Effort    string `json:"effort"`
	QuotaPool string `json:"quota_pool"`
	Reason    string `json:"reason"`
}

// AuditPoolSnapshot captures the evaluated quota pool telemetry at decision time.
type AuditPoolSnapshot struct {
	PoolID           string  `json:"pool_id"`
	PoolLabel        string  `json:"pool_label"`
	WeeklyUsedPct    float64 `json:"weekly_used_pct"`
	EffectiveWeekly  float64 `json:"effective_weekly_pct"`
	Burst5hPct       float64 `json:"burst_5h_pct"`
	EffectiveBurst5h float64 `json:"effective_burst_5h_pct"`
	DaysLeft         float64 `json:"days_left"`
	Pace             float64 `json:"pace"`
	Level            string  `json:"level"`
	Label            string  `json:"label"`
	InFlightCount    int     `json:"inflight_count"`
	Source           string  `json:"source"`
	Stale            bool    `json:"stale"`
}

// AuditEntry is a single persisted `model-buddy pick` audit log record in audit.jsonl.
type AuditEntry struct {
	ID                       string                  `json:"id"`
	Timestamp                time.Time               `json:"timestamp"`
	DurationMS               int64                   `json:"duration_ms"`
	Prompt                   string                  `json:"prompt"`
	PromptTruncated          bool                    `json:"prompt_truncated"`
	ExplicitLane             string                  `json:"explicit_lane,omitempty"`
	ExplicitTags             []string                `json:"explicit_tags,omitempty"`
	HarnessFilter            []string                `json:"harness_filter,omitempty"`
	ExcludeFilter            []string                `json:"exclude_filter,omitempty"`
	Critical                 bool                    `json:"critical"`
	Reserve                  bool                    `json:"reserve"`
	Fresh                    bool                    `json:"fresh"`
	QuotaPolicy              string                  `json:"quota_policy"`
	Lane                     string                  `json:"lane"`
	LaneName                 string                  `json:"lane_name"`
	Classifier               string                  `json:"classifier"`
	ClassifierFallbackReason string                  `json:"classifier_fallback_reason,omitempty"`
	MatchedTags              []string                `json:"matched_tags"`
	Harness                  string                  `json:"harness"`
	Model                    string                  `json:"model"`
	Effort                   string                  `json:"effort"`
	QuotaPool                string                  `json:"quota_pool"`
	ForcedFallback           bool                    `json:"forced_fallback"`
	Reserved                 bool                    `json:"reserved"`
	ReservationID            string                  `json:"reservation_id,omitempty"`
	CLIFlags                 []string                `json:"cli_flags"`
	Command                  []string                `json:"command"`
	Reason                   string                  `json:"reason"`
	Skipped                  []AuditSkippedCandidate `json:"skipped"`
	Warnings                 []string                `json:"warnings"`
	Error                    string                  `json:"error,omitempty"`
	PoolSnapshot             *AuditPoolSnapshot      `json:"pool_snapshot,omitempty"`
}

// AuditFilter controls filtering and pagination for AuditStore.List.
type AuditFilter struct {
	Lane    string
	Harness string
	Query   string
	Limit   int
}

// AuditSummary aggregates decision counts across all stored audit entries.
type AuditSummary struct {
	ByHarness map[string]int `json:"by_harness"`
	ByLane    map[string]int `json:"by_lane"`
	Fallbacks int            `json:"fallbacks"`
	Errors    int            `json:"errors"`
}

// AuditListResult is returned by AuditStore.List and GET /api/audit.
type AuditListResult struct {
	Entries  []AuditEntry `json:"entries"`
	Total    int          `json:"total"`
	Filtered int          `json:"filtered"`
	Summary  AuditSummary `json:"summary"`
}

// AuditStore manages flock-protected append, bounded trim, list, and clear
// operations on ~/.local/state/model-buddy/audit.jsonl.
type AuditStore struct {
	Paths      Paths
	MaxEntries int
	Now        func() time.Time
}

// NewAuditStore constructs an AuditStore backed by paths with default retention.
func NewAuditStore(paths Paths) *AuditStore {
	return &AuditStore{
		Paths:      paths,
		MaxEntries: DefaultMaxAuditEntries,
		Now:        time.Now,
	}
}

func (s *AuditStore) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *AuditStore) maxEntries() int {
	if s.MaxEntries > 0 {
		return s.MaxEntries
	}
	return DefaultMaxAuditEntries
}

func newAuditID() (string, error) {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate audit id: %w", err)
	}
	return "aud_" + hex.EncodeToString(buf[:]), nil
}

func truncateRunes(s string, maxRunes int) (string, bool) {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s, false
	}
	runes := []rune(s)
	return string(runes[:maxRunes]), true
}

func normalizeAuditEntry(entry AuditEntry, now time.Time) (AuditEntry, error) {
	if strings.TrimSpace(entry.ID) == "" {
		id, err := newAuditID()
		if err != nil {
			return AuditEntry{}, err
		}
		entry.ID = id
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = now.UTC()
	} else {
		entry.Timestamp = entry.Timestamp.UTC()
	}
	if entry.DurationMS < 0 {
		entry.DurationMS = 0
	}

	truncatedPrompt, didTruncate := truncateRunes(entry.Prompt, MaxAuditPromptRunes)
	if didTruncate {
		entry.Prompt = truncatedPrompt
		entry.PromptTruncated = true
	}

	if entry.MatchedTags == nil {
		entry.MatchedTags = []string{}
	}
	if entry.CLIFlags == nil {
		entry.CLIFlags = []string{}
	}
	if entry.Command == nil {
		entry.Command = []string{}
	}
	if entry.Skipped == nil {
		entry.Skipped = []AuditSkippedCandidate{}
	}
	if entry.Warnings == nil {
		entry.Warnings = []string{}
	}
	return entry, nil
}

// Append persists a single AuditEntry under exclusive flock on audit.lock,
// atomically trimming oldest entries when the retention cap is exceeded.
func (s *AuditStore) Append(entry AuditEntry) (AuditEntry, error) {
	normalized, err := normalizeAuditEntry(entry, s.now())
	if err != nil {
		return AuditEntry{}, err
	}

	line, err := json.Marshal(normalized)
	if err != nil {
		return AuditEntry{}, fmt.Errorf("marshal audit entry: %w", err)
	}

	maxCap := s.maxEntries()
	auditPath := s.Paths.AuditFile()

	err = WithFileLock(s.Paths.AuditLockFile(), func() error {
		if mkErr := os.MkdirAll(filepath.Dir(auditPath), DirPerm); mkErr != nil {
			return fmt.Errorf("create audit dir: %w", mkErr)
		}

		existingBytes, readErr := os.ReadFile(auditPath)
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return fmt.Errorf("read audit log: %w", readErr)
		}

		rawLines := splitNonEmptyLines(existingBytes)
		if len(rawLines)+1 <= maxCap {
			needsLeadingNewline := len(existingBytes) > 0 && existingBytes[len(existingBytes)-1] != '\n'
			f, openErr := os.OpenFile(auditPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, FilePerm)
			if openErr != nil {
				return fmt.Errorf("open audit log: %w", openErr)
			}
			var buf bytes.Buffer
			if needsLeadingNewline {
				buf.WriteByte('\n')
			}
			buf.Write(line)
			buf.WriteByte('\n')

			if _, wErr := f.Write(buf.Bytes()); wErr != nil {
				_ = f.Close()
				return fmt.Errorf("append audit entry: %w", wErr)
			}
			if sErr := f.Sync(); sErr != nil {
				_ = f.Close()
				return fmt.Errorf("sync audit log: %w", sErr)
			}
			if cErr := f.Close(); cErr != nil {
				return fmt.Errorf("close audit log: %w", cErr)
			}
			return nil
		}

		// Exceeding retention cap: keep only valid JSON lines + new entry, trimmed to maxCap,
		// and replace the file atomically (temp-file + fsync + rename).
		validLines := make([][]byte, 0, len(rawLines)+1)
		for _, rl := range rawLines {
			var probe AuditEntry
			if json.Unmarshal(rl, &probe) == nil {
				validLines = append(validLines, rl)
			}
		}
		validLines = append(validLines, line)
		if len(validLines) > maxCap {
			validLines = validLines[len(validLines)-maxCap:]
		}

		var out bytes.Buffer
		for _, vl := range validLines {
			out.Write(vl)
			out.WriteByte('\n')
		}
		return AtomicWriteFile(auditPath, out.Bytes(), FilePerm)
	})
	if err != nil {
		return AuditEntry{}, err
	}
	return normalized, nil
}

// List reads audit.jsonl under audit.lock, skipping malformed lines gracefully,
// and returns newest-first entries matching filter along with totals and summary counts.
func (s *AuditStore) List(filter AuditFilter) (AuditListResult, error) {
	result := AuditListResult{
		Entries: []AuditEntry{},
		Summary: AuditSummary{
			ByHarness: map[string]int{},
			ByLane:    map[string]int{},
		},
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultAuditListLimit
	}
	if limit > DefaultMaxAuditEntries {
		limit = DefaultMaxAuditEntries
	}

	laneFilter := strings.TrimSpace(filter.Lane)
	harnessFilter := strings.TrimSpace(filter.Harness)
	queryFilter := strings.ToLower(strings.TrimSpace(filter.Query))

	auditPath := s.Paths.AuditFile()
	err := WithFileLock(s.Paths.AuditLockFile(), func() error {
		f, openErr := os.Open(auditPath)
		if errors.Is(openErr, os.ErrNotExist) {
			return nil
		}
		if openErr != nil {
			return fmt.Errorf("open audit log: %w", openErr)
		}
		defer f.Close()

		all := make([]AuditEntry, 0)
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			raw := bytes.TrimSpace(scanner.Bytes())
			if len(raw) == 0 {
				continue
			}
			var entry AuditEntry
			if uErr := json.Unmarshal(raw, &entry); uErr != nil {
				continue
			}
			if entry.MatchedTags == nil {
				entry.MatchedTags = []string{}
			}
			if entry.CLIFlags == nil {
				entry.CLIFlags = []string{}
			}
			if entry.Command == nil {
				entry.Command = []string{}
			}
			if entry.Skipped == nil {
				entry.Skipped = []AuditSkippedCandidate{}
			}
			if entry.Warnings == nil {
				entry.Warnings = []string{}
			}
			all = append(all, entry)
		}
		if scanErr := scanner.Err(); scanErr != nil {
			return fmt.Errorf("scan audit log: %w", scanErr)
		}

		result.Total = len(all)
		for _, e := range all {
			if e.Harness != "" {
				result.Summary.ByHarness[e.Harness]++
			}
			if e.Lane != "" {
				result.Summary.ByLane[e.Lane]++
			}
			if e.Error != "" {
				result.Summary.Errors++
			} else if len(e.Skipped) > 0 || e.ForcedFallback {
				result.Summary.Fallbacks++
			}
		}

		// Iterate in reverse for newest-first ordering.
		for i := len(all) - 1; i >= 0; i-- {
			e := all[i]
			if !matchesAuditFilter(e, laneFilter, harnessFilter, queryFilter) {
				continue
			}
			result.Filtered++
			if len(result.Entries) < limit {
				result.Entries = append(result.Entries, e)
			}
		}
		return nil
	})
	if err != nil {
		return AuditListResult{}, err
	}
	return result, nil
}

// Clear atomically clears audit.jsonl under audit.lock.
func (s *AuditStore) Clear() error {
	return WithFileLock(s.Paths.AuditLockFile(), func() error {
		return AtomicWriteFile(s.Paths.AuditFile(), []byte{}, FilePerm)
	})
}

func matchesAuditFilter(e AuditEntry, laneFilter, harnessFilter, queryLower string) bool {
	if laneFilter != "" && !strings.EqualFold(e.Lane, laneFilter) {
		return false
	}
	if harnessFilter != "" && !strings.EqualFold(e.Harness, harnessFilter) {
		return false
	}
	if queryLower == "" {
		return true
	}

	if strings.Contains(strings.ToLower(e.Prompt), queryLower) ||
		strings.Contains(strings.ToLower(e.Reason), queryLower) ||
		strings.Contains(strings.ToLower(e.Harness), queryLower) ||
		strings.Contains(strings.ToLower(e.Model), queryLower) ||
		strings.Contains(strings.ToLower(e.Lane), queryLower) ||
		strings.Contains(strings.ToLower(e.LaneName), queryLower) ||
		strings.Contains(strings.ToLower(e.Error), queryLower) {
		return true
	}
	for _, tag := range e.MatchedTags {
		if strings.Contains(strings.ToLower(tag), queryLower) {
			return true
		}
	}
	for _, tag := range e.ExplicitTags {
		if strings.Contains(strings.ToLower(tag), queryLower) {
			return true
		}
	}
	return false
}

func splitNonEmptyLines(data []byte) [][]byte {
	if len(data) == 0 {
		return nil
	}
	parts := bytes.Split(data, []byte{'\n'})
	lines := make([][]byte, 0, len(parts))
	for _, p := range parts {
		trimmed := bytes.TrimSpace(p)
		if len(trimmed) > 0 {
			lines = append(lines, trimmed)
		}
	}
	return lines
}
