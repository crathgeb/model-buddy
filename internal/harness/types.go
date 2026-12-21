package harness

import (
	"context"
	"time"
)

// ModelSpec represents a discovered or configured model within a harness.
type ModelSpec struct {
	ID          string            `json:"id"`
	Label       string            `json:"label"`
	PoolID      string            `json:"pool_id"`
	Efforts     []string          `json:"efforts"`
	RawModelIDs map[string]string `json:"raw_model_ids,omitempty"`
	// EffortsUnknown distinguishes "effort levels were not reported" from an
	// empty Efforts list, which means the model has no effort setting.
	EffortsUnknown bool `json:"efforts_unknown,omitempty"`
	// Default marks the model the harness itself uses by default.
	Default bool `json:"default,omitempty"`
}

// PoolMeta describes a quota pool exposed by a harness.
type PoolMeta struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// PoolSnapshot is a point-in-time quota observation for one harness pool.
type PoolSnapshot struct {
	HarnessID      string     `json:"harness_id"`
	PoolID         string     `json:"pool_id"`
	PoolLabel      string     `json:"pool_label"`
	WeeklyUsedPct  float64    `json:"weekly_used_pct"`
	WeeklyResetAt  *time.Time `json:"weekly_reset_at,omitempty"`
	Burst5hPct     float64    `json:"burst_5h_pct"`
	Burst5hResetAt *time.Time `json:"burst_5h_reset_at,omitempty"`
	FetchedAt      time.Time  `json:"fetched_at"`
	Source         string     `json:"source"`
	Stale          bool       `json:"stale"`
}

// HarnessAdapter integrates a local AI coding harness (e.g., antigravity, claude-code).
type HarnessAdapter interface {
	ID() string
	DisplayName() string
	Binary() string
	SourceLabel() string
	DiscoveryCmd() string
	DiscoverModels(ctx context.Context) ([]ModelSpec, []PoolMeta, error)
	FetchQuota(ctx context.Context) ([]PoolSnapshot, error)
	FormatCLIArgs(model string, effort string, catalog []ModelSpec) []string
}

// QuotaFetchMode controls whether cached/SWR snapshots may be used or a live refresh is forced.
type QuotaFetchMode int

const (
	QuotaModeSWR QuotaFetchMode = iota
	QuotaModeFresh
)

// QuotaFetchResult holds snapshots and non-fatal diagnostics from a quota fetch.
type QuotaFetchResult struct {
	Snapshots  []PoolSnapshot
	Warnings   []string
	FromCache  bool
	SpawnedSWR bool
}

// SWRQuotaAdapter is optionally implemented by adapters that support SWR caching.
type SWRQuotaAdapter interface {
	FetchQuotaWithMode(ctx context.Context, mode QuotaFetchMode) (QuotaFetchResult, error)
}

// ModelCatalogCache is persisted at ~/.local/state/model-buddy/models/<harness>.json.
type ModelCatalogCache struct {
	FormatVersion int         `json:"format_version"`
	HarnessID     string      `json:"harness_id"`
	FetchedAt     time.Time   `json:"fetched_at"`
	Models        []ModelSpec `json:"models"`
	Pools         []PoolMeta  `json:"pools,omitempty"`
}

// UsageCache is persisted at ~/.local/state/model-buddy/usage/<harness>.json.
type UsageCache struct {
	HarnessID         string            `json:"harness_id"`
	FetchedAt         time.Time         `json:"fetched_at"`
	ObservedModelID   string            `json:"observed_model_id,omitempty"`
	GroupDescriptions map[string]string `json:"group_descriptions,omitempty"`
	Pools             []PoolSnapshot    `json:"pools"`
}
