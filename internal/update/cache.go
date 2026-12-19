package update

import (
	"context"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
)

// DefaultCacheTTL is how long a successful update check is reused.
const DefaultCacheTTL = 6 * time.Hour

// CheckResult is the outcome of an update check.
type CheckResult struct {
	CurrentVersion  string    `json:"current_version"`
	LatestVersion   string    `json:"latest_version"`
	UpdateAvailable bool      `json:"update_available"`
	ReleaseURL      string    `json:"release_url"`
	CheckedAt       time.Time `json:"checked_at"`
	Cached          bool      `json:"cached"`
}

type cacheFile struct {
	LatestVersion string    `json:"latest_version"`
	ReleaseURL    string    `json:"release_url"`
	CheckedAt     time.Time `json:"checked_at"`
}

// Checker performs update lookups with a persistent TTL cache.
type Checker struct {
	Source    Source
	CachePath string // update-check.json; empty disables caching
	Current   string
	TTL       time.Duration // zero means DefaultCacheTTL
	Now       func() time.Time
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Checker) ttl() time.Duration {
	if c.TTL > 0 {
		return c.TTL
	}
	return DefaultCacheTTL
}

// Check returns the latest release status. Unless force is set, a cache entry
// younger than the TTL is served without touching the network. A failed live
// lookup returns the error (stale caches are never served).
func (c *Checker) Check(ctx context.Context, force bool) (CheckResult, error) {
	if !force && c.CachePath != "" {
		var cf cacheFile
		err := store.ReadJSON(c.CachePath, &cf)
		if err == nil && NormalizeVersion(cf.LatestVersion) != "" {
			age := c.now().Sub(cf.CheckedAt)
			if age >= 0 && age < c.ttl() {
				return c.result(cf, true), nil
			}
		}
	}

	rel, err := c.Source.Latest(ctx)
	if err != nil {
		return CheckResult{}, err
	}
	cf := cacheFile{LatestVersion: rel.Version, ReleaseURL: rel.URL, CheckedAt: c.now().UTC()}
	if c.CachePath != "" {
		// Best effort: a read-only state dir must not break the check.
		_ = store.AtomicWriteJSON(c.CachePath, cf, store.FilePerm)
	}
	return c.result(cf, false), nil
}

func (c *Checker) result(cf cacheFile, cached bool) CheckResult {
	return CheckResult{
		CurrentVersion:  c.Current,
		LatestVersion:   cf.LatestVersion,
		UpdateAvailable: NewerVersion(cf.LatestVersion, c.Current),
		ReleaseURL:      cf.ReleaseURL,
		CheckedAt:       cf.CheckedAt,
		Cached:          cached,
	}
}
