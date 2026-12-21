package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultConfigAndLaneTTLs(t *testing.T) {
	cfg := Default()
	if err := cfg.ValidateAndNormalize(); err != nil {
		t.Fatalf("Default() failed validation: %v", err)
	}
	if cfg.SchemaVersion != 1 {
		t.Fatalf("expected schema_version 1, got %d", cfg.SchemaVersion)
	}
	if cfg.QuotaPolicy != "smart" {
		t.Fatalf("expected quota_policy smart, got %q", cfg.QuotaPolicy)
	}
	if cfg.DefaultLane != "everyday" {
		t.Fatalf("expected default_lane everyday, got %q", cfg.DefaultLane)
	}
	if cfg.Classifier.SystemOne.TimeoutMS != DefaultSystemOneTimeoutMS || DefaultSystemOneTimeoutMS != 6000 {
		t.Fatalf("expected default system_one timeout_ms 6000, got %d (const=%d)", cfg.Classifier.SystemOne.TimeoutMS, DefaultSystemOneTimeoutMS)
	}

	// ValidateAndNormalize restores default 6000ms when timeout_ms <= 0.
	cfgZero := Default()
	cfgZero.Classifier.SystemOne.TimeoutMS = 0
	if err := cfgZero.ValidateAndNormalize(); err != nil {
		t.Fatalf("ValidateAndNormalize zero timeout failed: %v", err)
	}
	if cfgZero.Classifier.SystemOne.TimeoutMS != DefaultSystemOneTimeoutMS {
		t.Fatalf("normalized system_one timeout_ms = %d, want %d", cfgZero.Classifier.SystemOne.TimeoutMS, DefaultSystemOneTimeoutMS)
	}

	wantTTLs := map[string]time.Duration{
		"hard":     15 * time.Minute,
		"everyday": 8 * time.Minute,
		"quick":    2 * time.Minute,
	}
	for id, want := range wantTTLs {
		lane, ok := cfg.FindLane(id)
		if !ok {
			t.Fatalf("missing default lane %q", id)
		}
		if got := lane.EffectiveReserveTTL(); got != want {
			t.Errorf("lane %q EffectiveReserveTTL() = %v, want %v", id, got, want)
		}
		if len(lane.Tags) < 15 {
			t.Errorf("lane %q expected richer default tags (>=15), got %d", id, len(lane.Tags))
		}
	}

	// Custom lane without explicit reserve_ttl defaults to 10m.
	custom := Lane{ID: "custom-ops", Name: "Custom Ops"}
	if got := custom.EffectiveReserveTTL(); got != 10*time.Minute {
		t.Errorf("custom lane EffectiveReserveTTL() = %v, want 10m", got)
	}
}

func TestDefaultConfigNamesNoModels(t *testing.T) {
	cfg := Default()
	if cfg.Classifier.LLM.Harness != "" || cfg.Classifier.LLM.Model != "" || cfg.Classifier.LLM.Effort != "" {
		t.Errorf("default LLM classifier must have no model, got %+v", cfg.Classifier.LLM)
	}
	for _, l := range cfg.Lanes {
		if len(l.Fallbacks) != 0 {
			t.Errorf("default lane %q must have no models, got %+v", l.ID, l.Fallbacks)
		}
	}
	for id, hc := range cfg.Harnesses {
		if len(hc.ExtraModels) != 0 {
			t.Errorf("default harness %q must have no extra_models, got %v", id, hc.ExtraModels)
		}
	}

	// "No models chosen yet" survives a save and load.
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, l := range loaded.Lanes {
		if l.Fallbacks == nil || len(l.Fallbacks) != 0 {
			t.Errorf("lane %q fallbacks = %#v, want empty list", l.ID, l.Fallbacks)
		}
	}
}

func TestLoadMissingReturnsDefault(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nonexistent", "config.yaml")
	cfg, err := Load(missing)
	if err != nil {
		t.Fatalf("Load missing file returned error: %v", err)
	}
	if cfg.DefaultLane != "everyday" || len(cfg.Lanes) != 3 {
		t.Fatalf("unexpected default config: %+v", cfg)
	}
}

func TestSaveAndLoadAtomicPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfgdir")
	path := filepath.Join(dir, "config.yaml")

	cfg := Default()
	cfg.Lanes[0].Tags = append(cfg.Lanes[0].Tags, "  Security ", "", "DEBUG")
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat dir: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0700 {
		t.Errorf("config dir perm = %o, want 0700", perm)
	}

	fileInfo, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat file: %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0600 {
		t.Errorf("config file perm = %o, want 0600", perm)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load saved config failed: %v", err)
	}
	if loaded.QuotaPolicy != cfg.QuotaPolicy || len(loaded.Lanes) != len(cfg.Lanes) {
		t.Fatalf("round-trip mismatch: got %+v", loaded)
	}
	// Verify tag normalization deduplicated "Security" / "DEBUG" / "".
	seen := map[string]bool{}
	for _, tag := range loaded.Lanes[0].Tags {
		if tag == "" || seen[tag] {
			t.Errorf("tag not normalized/deduplicated: %q", tag)
		}
		seen[tag] = true
	}
}

func TestValidationRejectsInvalidConfigs(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{
			name:   "bad schema version",
			mutate: func(c *Config) { c.SchemaVersion = 2 },
		},
		{
			name:   "bad quota policy",
			mutate: func(c *Config) { c.QuotaPolicy = "aggressive" },
		},
		{
			name:   "bad classifier mode",
			mutate: func(c *Config) { c.Classifier.Mode = "magic" },
		},
		{
			name:   "no lanes",
			mutate: func(c *Config) { c.Lanes = nil },
		},
		{
			name:   "invalid lane id uppercase",
			mutate: func(c *Config) { c.Lanes[0].ID = "Hard_Lane" },
		},
		{
			name:   "duplicate lane id",
			mutate: func(c *Config) { c.Lanes[1].ID = c.Lanes[0].ID },
		},
		{
			name:   "empty lane name",
			mutate: func(c *Config) { c.Lanes[0].Name = "   " },
		},
		{
			name:   "invalid reserve_ttl string",
			mutate: func(c *Config) { c.Lanes[0].ReserveTTL = "not-a-duration" },
		},
		{
			name:   "zero reserve_ttl",
			mutate: func(c *Config) { c.Lanes[0].ReserveTTL = "0s" },
		},
		{
			name:   "negative reserve_ttl",
			mutate: func(c *Config) { c.Lanes[0].ReserveTTL = "-5m" },
		},
		{
			name:   "empty fallback harness",
			mutate: func(c *Config) { c.Lanes[0].Fallbacks = []Fallback{{Model: "m"}} },
		},
		{
			name:   "empty fallback model",
			mutate: func(c *Config) { c.Lanes[0].Fallbacks = []Fallback{{Harness: "h", Model: "  "}} },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			tc.mutate(cfg)
			if err := cfg.ValidateAndNormalize(); err == nil {
				t.Errorf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}

func TestOrphanedDefaultLaneFallback(t *testing.T) {
	cfg := Default()
	cfg.DefaultLane = "nonexistent"
	if err := cfg.ValidateAndNormalize(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DefaultLane != "everyday" {
		t.Errorf("expected orphaned default_lane to fallback to everyday, got %q", cfg.DefaultLane)
	}

	// If everyday is also absent, falls back to lanes[0].ID.
	cfg.Lanes = []Lane{cfg.Lanes[0]}
	cfg.DefaultLane = "missing"
	if err := cfg.ValidateAndNormalize(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DefaultLane != "hard" {
		t.Errorf("expected fallback to lanes[0].ID (hard), got %q", cfg.DefaultLane)
	}
}

func TestCustomHarnessConfigRoundTripAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := Default()
	cfg.Harnesses["my-cli"] = HarnessConfig{
		Enabled:     true,
		ExtraModels: []string{"my-manual-model"},
		Type:        " CUSTOM ",
		DisplayName: " My Custom CLI ",
		Binary:      " my-cli ",
		DiscoverCmd: "my-cli models --json",
		UsageCmd:    "my-cli usage --json",
		TimeoutMS:   2500,
		ModelFlag:   "-m",
		EffortFlag:  "-e",
		DefaultPool: "my-pool",
		SourceLabel: "my-cli usage",
	}

	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save custom harness config: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load custom harness config: %v", err)
	}
	got, ok := loaded.Harnesses["my-cli"]
	if !ok {
		t.Fatalf("missing custom harness my-cli after round-trip")
	}
	if got.Type != "custom" || got.DisplayName != "My Custom CLI" || got.Binary != "my-cli" ||
		got.DiscoverCmd != "my-cli models --json" || got.UsageCmd != "my-cli usage --json" ||
		got.TimeoutMS != 2500 || got.ModelFlag != "-m" || got.EffortFlag != "-e" ||
		got.DefaultPool != "my-pool" || got.SourceLabel != "my-cli usage" {
		t.Fatalf("unexpected normalized custom harness config: %+v", got)
	}

	// Reject invalid harness type or negative timeout_ms.
	badType := Default()
	badType.Harnesses["bad"] = HarnessConfig{Enabled: true, Type: "wasm"}
	if err := badType.ValidateAndNormalize(); err == nil {
		t.Errorf("expected validation error for unsupported harness type")
	}

	badTimeout := Default()
	badTimeout.Harnesses["bad"] = HarnessConfig{Enabled: true, Type: "custom", TimeoutMS: -100}
	if err := badTimeout.ValidateAndNormalize(); err == nil {
		t.Errorf("expected validation error for negative timeout_ms")
	}
}

func TestLoadDistinguishesReadErrorFromInvalidConfig(t *testing.T) {
	dir := t.TempDir()

	// 1. OS read error (reading a directory fails with EISDIR).
	if _, err := Load(dir); err == nil {
		t.Fatal("expected error reading directory as config file")
	} else {
		if !IsReadError(err) || !errors.Is(err, ErrConfigRead) {
			t.Errorf("expected IsReadError / ErrConfigRead for directory read, got %v", err)
		}
		if errors.Is(err, ErrConfigInvalid) {
			t.Errorf("directory read error must not match ErrConfigInvalid: %v", err)
		}
	}

	// 2. Permission denied read error (when not running as root).
	if os.Geteuid() != 0 {
		noPermPath := filepath.Join(dir, "unreadable.yaml")
		if err := os.WriteFile(noPermPath, []byte("schema_version: 1\n"), 0000); err != nil {
			t.Fatalf("write unreadable file: %v", err)
		}
		defer os.Chmod(noPermPath, 0600)
		if _, err := Load(noPermPath); err == nil {
			t.Fatal("expected permission error reading 0000 config file")
		} else if !IsReadError(err) || !errors.Is(err, ErrConfigRead) {
			t.Errorf("expected ErrConfigRead for permission error, got %v", err)
		}
	}

	// 3. Invalid YAML syntax -> ErrConfigInvalid (not IsReadError).
	badYAMLPath := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(badYAMLPath, []byte(":::not: [valid: yaml"), 0600); err != nil {
		t.Fatalf("write bad yaml: %v", err)
	}
	if _, err := Load(badYAMLPath); err == nil {
		t.Fatal("expected parse error for invalid YAML")
	} else {
		if IsReadError(err) || errors.Is(err, ErrConfigRead) {
			t.Errorf("invalid YAML must not be classified as read error: %v", err)
		}
		if !errors.Is(err, ErrConfigInvalid) {
			t.Errorf("expected ErrConfigInvalid for invalid YAML, got %v", err)
		}
	}

	// 4. Schema validation failure -> ErrConfigInvalid (not IsReadError).
	badSchemaPath := filepath.Join(dir, "bad-schema.yaml")
	if err := os.WriteFile(badSchemaPath, []byte("schema_version: 1\nquota_policy: bogus\n"), 0600); err != nil {
		t.Fatalf("write bad schema yaml: %v", err)
	}
	if _, err := Load(badSchemaPath); err == nil {
		t.Fatal("expected validation error for bad schema")
	} else {
		if IsReadError(err) || errors.Is(err, ErrConfigRead) {
			t.Errorf("schema error must not be classified as read error: %v", err)
		}
		if !errors.Is(err, ErrConfigInvalid) {
			t.Errorf("expected ErrConfigInvalid for schema error, got %v", err)
		}
	}
}

func TestLaneDescriptions(t *testing.T) {
	for _, l := range Default().Lanes {
		if l.Description == "" || l.Description != DefaultDescriptionForLane(l.ID) {
			t.Fatalf("default lane %q description = %q", l.ID, l.Description)
		}
	}

	// Existing configs without a description get the built-in one without it
	// being written into the lane.
	cfg := Default()
	cfg.Lanes[0].Description = ""
	cfg.Lanes[1].Description = "  My everyday work.  "
	cfg.Lanes[2].Description = "   "
	if err := cfg.ValidateAndNormalize(); err != nil {
		t.Fatalf("ValidateAndNormalize: %v", err)
	}
	if got := cfg.Lanes[0].Description; got != "" {
		t.Fatalf("hard description = %q, want empty", got)
	}
	if got := cfg.Lanes[0].EffectiveDescription(); got != DefaultDescriptionForLane("hard") {
		t.Fatalf("hard effective description = %q", got)
	}
	if got := cfg.Lanes[1].EffectiveDescription(); got != "My everyday work." || cfg.Lanes[1].Description != got {
		t.Fatalf("everyday description = %q", got)
	}
	if got := cfg.Lanes[2].EffectiveDescription(); got != DefaultDescriptionForLane("quick") {
		t.Fatalf("quick effective description = %q", got)
	}
	if got := (Lane{ID: "custom-ops"}).EffectiveDescription(); got != "" {
		t.Fatalf("custom lane effective description = %q, want empty", got)
	}
}
