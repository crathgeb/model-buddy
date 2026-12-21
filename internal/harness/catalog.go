package harness

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
)

// model-buddy never ships model names or effort levels. Every ModelSpec comes
// from live discovery, observed usage, or the user's own config. When discovery
// fails, ResolveCatalog degrades to real data (or nothing) plus a warning.

const (
	// CatalogFormatVersion identifies catalogs whose models all came from real
	// discovery. Files without this exact version are ignored: v0.3.0 and older
	// saved compiled-in model lists in the same place. Bump it whenever older
	// files must no longer be trusted.
	CatalogFormatVersion = 2

	// CatalogFreshTTL is how long a saved catalog is used without rediscovery.
	CatalogFreshTTL = time.Hour
	// CatalogStaleAfter is the age at which a catalog is reported as stale even
	// if nothing failed.
	CatalogStaleAfter = 7 * 24 * time.Hour
	// CatalogDiscoverBudget bounds discovery that runs as part of another command.
	CatalogDiscoverBudget = 5 * time.Second
)

// CatalogMode controls when ResolveCatalog runs live discovery.
type CatalogMode int

const (
	// CatalogAuto uses a fresh saved catalog and otherwise discovers.
	CatalogAuto CatalogMode = iota
	// CatalogSWR is CatalogAuto, but an old saved catalog is returned at once
	// and refreshed in the background when the adapter supports it.
	CatalogSWR
	// CatalogCached never runs discovery and never writes to disk.
	CatalogCached
	// CatalogRefresh always discovers.
	CatalogRefresh
)

// Catalog is the resolved set of models for one harness.
type Catalog struct {
	Models    []ModelSpec
	Pools     []PoolMeta
	FetchedAt time.Time
	// Complete reports that Models came from discovery, so a model that is
	// absent is really missing. Observed-only lists are never complete.
	Complete bool
	// Stale reports that Models could not be refreshed or are very old.
	Stale    bool
	Warnings []string
}

// DefaultModel returns the model the harness itself marks as its default. For a
// complete catalog without one, it returns the first model the harness lists.
func (c Catalog) DefaultModel() (ModelSpec, bool) {
	for _, m := range c.Models {
		if m.Default {
			return m, true
		}
	}
	if c.Complete && len(c.Models) > 0 {
		return c.Models[0], true
	}
	return ModelSpec{}, false
}

// Optional adapter capabilities used by ResolveCatalog.
type (
	extraModelsAdapter interface {
		withExtraModels(models []ModelSpec) []ModelSpec
	}
	observedModelsAdapter interface {
		observedModels() []ModelSpec
	}
	// localDiscoveryAdapter marks discovery that only reads local files, which
	// is cheap enough to run every time.
	localDiscoveryAdapter interface {
		localDiscovery() bool
	}
	backgroundRefreshAdapter interface {
		spawnBackgroundRefresh() error
	}
)

// ResolveCatalog returns the best available model catalog for adapter. It never
// fails: problems are reported in Catalog.Warnings.
func ResolveCatalog(ctx context.Context, paths store.Paths, adapter HarnessAdapter, mode CatalogMode, now time.Time) Catalog {
	id := adapter.ID()
	cached, cacheErr := LoadModelCatalog(paths, id)
	if cacheErr != nil || (cached != nil && len(cached.Models) == 0) {
		cached = nil
	}

	if cached != nil {
		age := now.Sub(cached.FetchedAt)
		switch mode {
		case CatalogCached:
			return fromCache(adapter, cached, now)
		case CatalogAuto, CatalogSWR:
			if isLocalDiscovery(adapter) {
				break
			}
			if age <= CatalogFreshTTL {
				return fromCache(adapter, cached, now)
			}
			if bg, ok := adapter.(backgroundRefreshAdapter); ok && mode == CatalogSWR {
				if err := bg.spawnBackgroundRefresh(); err == nil {
					return fromCache(adapter, cached, now)
				}
			}
		}
	}
	if mode == CatalogCached {
		return Catalog{Models: withExtras(adapter, nil)}
	}

	dCtx := ctx
	if mode != CatalogRefresh {
		var cancel context.CancelFunc
		dCtx, cancel = context.WithTimeout(ctx, CatalogDiscoverBudget)
		defer cancel()
	}
	models, pools, err := adapter.DiscoverModels(dCtx)
	if err == nil {
		cat := Catalog{Models: models, Pools: pools, FetchedAt: now, Complete: len(models) > 0}
		// An adapter may record that its source is older than this call.
		if saved, sErr := LoadModelCatalog(paths, id); sErr == nil && saved != nil {
			cat.FetchedAt = saved.FetchedAt
		}
		markOldCatalog(&cat, id, now)
		return cat
	}

	failure := fmt.Sprintf("%s model discovery failed: %v", id, err)
	if cached != nil && !errors.Is(err, errOtherAccount) {
		cat := fromCache(adapter, cached, now)
		cat.Stale = true
		cat.Warnings = []string{fmt.Sprintf("%s; using models saved %s", failure, cached.FetchedAt.Format(time.RFC3339))}
		return cat
	}

	var observed []ModelSpec
	if oa, ok := adapter.(observedModelsAdapter); ok {
		observed = oa.observedModels()
	}
	cat := Catalog{Models: withExtras(adapter, observed)}
	if len(cat.Models) > 0 {
		cat.Warnings = []string{failure + "; showing only observed models and extra_models"}
	} else {
		cat.Warnings = []string{failure + "; no models available"}
	}
	return cat
}

func fromCache(adapter HarnessAdapter, cached *ModelCatalogCache, now time.Time) Catalog {
	cat := Catalog{
		Models:    withExtras(adapter, cached.Models),
		Pools:     cached.Pools,
		FetchedAt: cached.FetchedAt,
		Complete:  true,
	}
	markOldCatalog(&cat, adapter.ID(), now)
	return cat
}

func markOldCatalog(cat *Catalog, harnessID string, now time.Time) {
	if len(cat.Models) == 0 || cat.FetchedAt.IsZero() || now.Sub(cat.FetchedAt) <= CatalogStaleAfter {
		return
	}
	cat.Stale = true
	cat.Warnings = append(cat.Warnings, fmt.Sprintf("%s model list is stale (last updated %s)", harnessID, cat.FetchedAt.Format(time.RFC3339)))
}

func isLocalDiscovery(adapter HarnessAdapter) bool {
	l, ok := adapter.(localDiscoveryAdapter)
	return ok && l.localDiscovery()
}

func withExtras(adapter HarnessAdapter, models []ModelSpec) []ModelSpec {
	if ea, ok := adapter.(extraModelsAdapter); ok {
		return ea.withExtraModels(models)
	}
	return models
}

var errNoModels = errors.New("no models returned")

// unknownModel describes a model known only by ID. Its efforts are unknown and
// must stay that way: guessing them from the name is not allowed.
func unknownModel(id, poolID string) ModelSpec {
	return ModelSpec{ID: id, Label: id, PoolID: poolID, Efforts: []string{}, EffortsUnknown: true}
}

// appendUnknownModels returns a copy of models plus any new, non-empty ids.
func appendUnknownModels(models []ModelSpec, ids []string, poolFor func(id string) string) []ModelSpec {
	out := make([]ModelSpec, len(models), len(models)+len(ids))
	copy(out, models)
	seen := make(map[string]bool, len(models)+len(ids))
	for _, m := range models {
		seen[m.ID] = true
	}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, unknownModel(id, poolFor(id)))
	}
	return out
}
