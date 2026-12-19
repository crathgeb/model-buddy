package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
	"gopkg.in/yaml.v3"
)

const (
	CurrentSchemaVersion      = 1
	DefaultSystemOneTimeoutMS = 6000
)

var (
	// ErrConfigRead indicates an OS/filesystem I/O error while reading config.yaml.
	ErrConfigRead = errors.New("read config")
	// ErrConfigInvalid indicates YAML parse or schema validation failure in config.yaml.
	ErrConfigInvalid = errors.New("invalid config")

	laneIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
)

// IsReadError reports whether err represents a filesystem/I/O error from Load.
func IsReadError(err error) bool {
	return errors.Is(err, ErrConfigRead)
}

// Config is the root schema of ~/.config/model-buddy/config.yaml.
type Config struct {
	SchemaVersion int                      `yaml:"schema_version" json:"schema_version"`
	Harnesses     map[string]HarnessConfig `yaml:"harnesses" json:"harnesses"`
	QuotaPolicy   string                   `yaml:"quota_policy" json:"quota_policy"`
	Classifier    ClassifierConfig         `yaml:"classifier" json:"classifier"`
	DefaultLane   string                   `yaml:"default_lane" json:"default_lane"`
	Lanes         []Lane                   `yaml:"lanes" json:"lanes"`
}

// HarnessConfig configures an individual harness adapter.
// Built-in harnesses (claude-code, antigravity, codex) use Type == "".
// User-defined shell adapters set Type == "custom" along with optional
// shell command and CLI flag overrides.
type HarnessConfig struct {
	Enabled     bool     `yaml:"enabled" json:"enabled"`
	ExtraModels []string `yaml:"extra_models" json:"extra_models"`
	Type        string   `yaml:"type,omitempty" json:"type,omitempty"`
	DisplayName string   `yaml:"display_name,omitempty" json:"display_name,omitempty"`
	Binary      string   `yaml:"binary,omitempty" json:"binary,omitempty"`
	DiscoverCmd string   `yaml:"discover_cmd,omitempty" json:"discover_cmd,omitempty"`
	UsageCmd    string   `yaml:"usage_cmd,omitempty" json:"usage_cmd,omitempty"`
	TimeoutMS   int      `yaml:"timeout_ms,omitempty" json:"timeout_ms,omitempty"`
	ModelFlag   string   `yaml:"model_flag,omitempty" json:"model_flag,omitempty"`
	EffortFlag  string   `yaml:"effort_flag,omitempty" json:"effort_flag,omitempty"`
	DefaultPool string   `yaml:"default_pool,omitempty" json:"default_pool,omitempty"`
	SourceLabel string   `yaml:"source_label,omitempty" json:"source_label,omitempty"`
}

// ClassifierConfig selects and configures task classification.
type ClassifierConfig struct {
	Mode      string          `yaml:"mode" json:"mode"`
	SystemOne SystemOneConfig `yaml:"system_one" json:"system_one"`
	LLM       LLMConfig       `yaml:"llm" json:"llm"`
}

// SystemOneConfig configures the System One classifier (M3).
type SystemOneConfig struct {
	ActiveModel string `yaml:"active_model" json:"active_model"`
	Endpoint    string `yaml:"endpoint" json:"endpoint"`
	APIKeyEnv   string `yaml:"api_key_env" json:"api_key_env"`
	TimeoutMS   int    `yaml:"timeout_ms" json:"timeout_ms"`
}

// LLMConfig configures the Harness LLM classifier (M3).
type LLMConfig struct {
	Harness   string `yaml:"harness" json:"harness"`
	Model     string `yaml:"model" json:"model"`
	Effort    string `yaml:"effort" json:"effort"`
	TimeoutMS int    `yaml:"timeout_ms" json:"timeout_ms"`
}

// Lane defines a routing tier with classification tags and ordered fallbacks.
type Lane struct {
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	// Description tells the non-deterministic classifiers what complexity of
	// task belongs in this lane. See EffectiveDescription.
	Description string     `yaml:"description,omitempty" json:"description,omitempty"`
	Default     bool       `yaml:"default,omitempty" json:"default,omitempty"`
	ReserveTTL  string     `yaml:"reserve_ttl,omitempty" json:"reserve_ttl,omitempty"`
	Tags        []string   `yaml:"tags" json:"tags"`
	Fallbacks   []Fallback `yaml:"fallbacks" json:"fallbacks"`
}

// Fallback defines a single ordered (harness, model, effort) candidate in a lane.
type Fallback struct {
	Harness string `yaml:"harness" json:"harness"`
	Model   string `yaml:"model" json:"model"`
	Effort  string `yaml:"effort" json:"effort"`
}

// DefaultReserveTTLForLane returns the default reservation TTL for a lane ID.
func DefaultReserveTTLForLane(laneID string) time.Duration {
	switch laneID {
	case "hard":
		return 15 * time.Minute
	case "everyday":
		return 8 * time.Minute
	case "quick":
		return 2 * time.Minute
	default:
		return store.DefaultInflightTTL
	}
}

// EffectiveReserveTTL returns the parsed ReserveTTL for the lane, or the
// per-lane default if ReserveTTL is unset.
func (l Lane) EffectiveReserveTTL() time.Duration {
	if strings.TrimSpace(l.ReserveTTL) != "" {
		if d, err := time.ParseDuration(strings.TrimSpace(l.ReserveTTL)); err == nil && d > 0 {
			return d
		}
	}
	return DefaultReserveTTLForLane(l.ID)
}

// DefaultDescriptionForLane returns the built-in complexity description for a
// lane ID, or "" for custom lanes.
func DefaultDescriptionForLane(laneID string) string {
	switch laneID {
	case "hard":
		return "Deep reasoning required: designing systems or data models, planning migrations or rollouts, security audits, diagnosing unexplained, intermittent or concurrency bugs, performance problems, production incidents."
	case "everyday":
		return "Writing or changing code with a clear scope: implement or add a feature, endpoint, caching or retry logic, write tests, refactor, review code, fix an ordinary bug."
	case "quick":
		return "Trivial, low-effort requests: say or return a greeting such as hello world, ping, spawn an agent for a simple reply, answer a simple question, find where something is, list or summarize files, run a command, fix a typo, rename, bump a version or add a comment."
	default:
		return ""
	}
}

// EffectiveDescription returns the lane's configured Description, or the
// built-in default for its ID if unset.
func (l Lane) EffectiveDescription() string {
	if d := strings.TrimSpace(l.Description); d != "" {
		return d
	}
	return DefaultDescriptionForLane(l.ID)
}

// Default returns the default Config matching docs/spec.md §3.1.
func Default() *Config {
	return &Config{
		SchemaVersion: CurrentSchemaVersion,
		Harnesses: map[string]HarnessConfig{
			"claude-code": {
				Enabled:     true,
				ExtraModels: []string{},
			},
			"antigravity": {
				Enabled:     true,
				ExtraModels: []string{},
			},
		},
		QuotaPolicy: "smart",
		Classifier: ClassifierConfig{
			Mode: "deterministic",
			SystemOne: SystemOneConfig{
				ActiveModel: "",
				Endpoint:    "",
				APIKeyEnv:   "TYPESAFE_API_KEY",
				TimeoutMS:   DefaultSystemOneTimeoutMS,
			},
			LLM: LLMConfig{
				Harness:   "antigravity",
				Model:     "gemini-4-hydrogen",
				Effort:    "low",
				TimeoutMS: 4000,
			},
		},
		DefaultLane: "everyday",
		Lanes: []Lane{
			{
				ID:          "hard",
				Name:        "Hard / Deep Work",
				Description: DefaultDescriptionForLane("hard"),
				Default:     true,
				ReserveTTL:  "15m",
				Tags: []string{
					"architecture", "debug", "race condition", "planning",
					"security", "root-cause", "deadlock", "concurrency",
					"system design", "migration", "performance", "profiling",
					"memory leak", "distributed", "rfc", "breaking change", "incident",
				},
				Fallbacks: []Fallback{
					{Harness: "claude-code", Model: "opus", Effort: "high"},
					{Harness: "antigravity", Model: "gemini-4-neon", Effort: "high"},
					{Harness: "antigravity", Model: "claude-opus-5-5", Effort: "high"},
				},
			},
			{
				ID:          "everyday",
				Name:        "Everyday Coding",
				Description: DefaultDescriptionForLane("everyday"),
				Default:     true,
				ReserveTTL:  "8m",
				Tags: []string{
					"feature", "tests", "refactor", "code review",
					"bugfix", "bug fix", "api", "implement",
					"endpoint", "component", "unit test", "integration test",
					"schema", "cli", "middleware", "cleanup",
				},
				Fallbacks: []Fallback{
					{Harness: "claude-code", Model: "sonnet", Effort: "medium"},
					{Harness: "antigravity", Model: "gemini-4-carbon", Effort: "medium"},
					{Harness: "antigravity", Model: "claude-sonnet-5-5", Effort: "medium"},
				},
			},
			{
				ID:          "quick",
				Name:        "Quick & Light",
				Description: DefaultDescriptionForLane("quick"),
				Default:     true,
				ReserveTTL:  "2m",
				Tags: []string{
					"search", "summarize", "docs", "rename",
					"quick", "small edit", "typo", "comment",
					"readme", "format", "explain", "lookup",
					"changelog", "docstring", "tldr", "grep",
				},
				Fallbacks: []Fallback{
					{Harness: "antigravity", Model: "gemini-4-hydrogen", Effort: "low"},
					{Harness: "claude-code", Model: "haiku", Effort: ""},
				},
			},
		},
	}
}

// ValidateAndNormalize checks all schema invariants and normalizes tags, defaults,
// and slices in place.
func (c *Config) ValidateAndNormalize() error {
	if c == nil {
		return errors.New("config is nil")
	}

	if c.SchemaVersion == 0 {
		c.SchemaVersion = CurrentSchemaVersion
	}
	if c.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("unsupported schema_version %d (expected %d)", c.SchemaVersion, CurrentSchemaVersion)
	}

	if c.Harnesses == nil {
		c.Harnesses = map[string]HarnessConfig{}
	}
	for id, hc := range c.Harnesses {
		if strings.TrimSpace(id) == "" {
			return errors.New("harness id must not be empty")
		}
		hc.ExtraModels = normalizeStringSlice(hc.ExtraModels, false)
		hc.Type = strings.ToLower(strings.TrimSpace(hc.Type))
		hc.DisplayName = strings.TrimSpace(hc.DisplayName)
		hc.Binary = strings.TrimSpace(hc.Binary)
		hc.DiscoverCmd = strings.TrimSpace(hc.DiscoverCmd)
		hc.UsageCmd = strings.TrimSpace(hc.UsageCmd)
		hc.ModelFlag = strings.TrimSpace(hc.ModelFlag)
		hc.EffortFlag = strings.TrimSpace(hc.EffortFlag)
		hc.DefaultPool = strings.TrimSpace(hc.DefaultPool)
		hc.SourceLabel = strings.TrimSpace(hc.SourceLabel)

		switch hc.Type {
		case "", "custom":
		default:
			return fmt.Errorf("harness %q has invalid type %q (must be empty or \"custom\")", id, hc.Type)
		}
		if hc.TimeoutMS < 0 {
			return fmt.Errorf("harness %q timeout_ms must be non-negative (got %d)", id, hc.TimeoutMS)
		}
		c.Harnesses[id] = hc
	}

	switch c.QuotaPolicy {
	case "spread", "smart", "quality":
	default:
		return fmt.Errorf("invalid quota_policy %q (must be spread, smart, or quality)", c.QuotaPolicy)
	}

	switch c.Classifier.Mode {
	case "deterministic", "system_one", "llm":
	default:
		return fmt.Errorf("invalid classifier.mode %q (must be deterministic, system_one, or llm)", c.Classifier.Mode)
	}

	if c.Classifier.SystemOne.TimeoutMS <= 0 {
		c.Classifier.SystemOne.TimeoutMS = DefaultSystemOneTimeoutMS
	}
	if c.Classifier.SystemOne.APIKeyEnv == "" {
		c.Classifier.SystemOne.APIKeyEnv = "TYPESAFE_API_KEY"
	}
	if c.Classifier.LLM.TimeoutMS <= 0 {
		c.Classifier.LLM.TimeoutMS = 4000
	}

	if len(c.Lanes) == 0 {
		return errors.New("at least one routing lane is required")
	}

	seenLanes := make(map[string]bool, len(c.Lanes))
	for i := range c.Lanes {
		lane := &c.Lanes[i]
		lane.ID = strings.TrimSpace(lane.ID)
		if !laneIDPattern.MatchString(lane.ID) {
			return fmt.Errorf("lanes[%d].id %q must be lowercase kebab-case matching %s", i, lane.ID, laneIDPattern.String())
		}
		if seenLanes[lane.ID] {
			return fmt.Errorf("duplicate lane id %q", lane.ID)
		}
		seenLanes[lane.ID] = true

		lane.Name = strings.TrimSpace(lane.Name)
		if lane.Name == "" {
			return fmt.Errorf("lane %q name must not be empty", lane.ID)
		}

		lane.Description = strings.TrimSpace(lane.Description)

		lane.ReserveTTL = strings.TrimSpace(lane.ReserveTTL)
		if lane.ReserveTTL != "" {
			d, err := time.ParseDuration(lane.ReserveTTL)
			if err != nil {
				return fmt.Errorf("lane %q has invalid reserve_ttl %q: %w", lane.ID, lane.ReserveTTL, err)
			}
			if d <= 0 {
				return fmt.Errorf("lane %q reserve_ttl %q must be positive", lane.ID, lane.ReserveTTL)
			}
		}

		lane.Tags = normalizeStringSlice(lane.Tags, true)

		if len(lane.Fallbacks) == 0 {
			return fmt.Errorf("lane %q must define at least one fallback", lane.ID)
		}
		for j := range lane.Fallbacks {
			fb := &lane.Fallbacks[j]
			fb.Harness = strings.TrimSpace(fb.Harness)
			fb.Model = strings.TrimSpace(fb.Model)
			fb.Effort = strings.TrimSpace(fb.Effort)
			if fb.Harness == "" {
				return fmt.Errorf("lane %q fallbacks[%d].harness must not be empty", lane.ID, j)
			}
			if fb.Model == "" {
				return fmt.Errorf("lane %q fallbacks[%d].model must not be empty", lane.ID, j)
			}
		}
	}

	c.DefaultLane = strings.TrimSpace(c.DefaultLane)
	if c.DefaultLane == "" || !seenLanes[c.DefaultLane] {
		if seenLanes["everyday"] {
			c.DefaultLane = "everyday"
		} else {
			c.DefaultLane = c.Lanes[0].ID
		}
	}

	return nil
}

// FindLane looks up a lane by ID.
func (c *Config) FindLane(id string) (Lane, bool) {
	for _, l := range c.Lanes {
		if l.ID == id {
			return l, true
		}
	}
	return Lane{}, false
}

// HarnessEnabled reports whether a harness ID is enabled in config.
func (c *Config) HarnessEnabled(id string) bool {
	hc, ok := c.Harnesses[id]
	return ok && hc.Enabled
}

// ExtraModelsFor returns configured extra_models for a harness ID.
func (c *Config) ExtraModelsFor(id string) []string {
	hc, ok := c.Harnesses[id]
	if !ok {
		return nil
	}
	return hc.ExtraModels
}

// Load reads and validates config.yaml from path (or default XDG path if empty).
// If the file does not exist, Default() is returned without error.
func Load(path string) (*Config, error) {
	if path == "" {
		path = store.DefaultPaths().ConfigFile()
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w %s: %w", ErrConfigRead, path, err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("%w %s: parse yaml: %w", ErrConfigInvalid, path, err)
	}
	if err := cfg.ValidateAndNormalize(); err != nil {
		return nil, fmt.Errorf("%w %s: %w", ErrConfigInvalid, path, err)
	}
	return &cfg, nil
}

// Save validates and atomically writes cfg to path (or default XDG path if empty).
func Save(path string, cfg *Config) error {
	if path == "" {
		path = store.DefaultPaths().ConfigFile()
	}
	if err := cfg.ValidateAndNormalize(); err != nil {
		return err
	}
	data, err := MarshalYAML(cfg)
	if err != nil {
		return err
	}
	return store.AtomicWriteFile(path, data, store.FilePerm)
}

// MarshalYAML encodes cfg as YAML bytes.
func MarshalYAML(cfg *Config) ([]byte, error) {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("marshal config yaml: %w", err)
	}
	return data, nil
}

func normalizeStringSlice(in []string, lowercase bool) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if lowercase {
			s = strings.ToLower(s)
		}
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
