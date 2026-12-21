package harness

import (
	"errors"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/store"
)

// Registry holds registered HarnessAdapter instances keyed by ID.
type Registry struct {
	adapters map[string]HarnessAdapter
	order    []string
}

// NewRegistry builds a Registry from the given adapters.
func NewRegistry(adapters ...HarnessAdapter) *Registry {
	r := &Registry{
		adapters: make(map[string]HarnessAdapter, len(adapters)),
		order:    make([]string, 0, len(adapters)),
	}
	for _, a := range adapters {
		r.Register(a)
	}
	return r
}

// Register adds or replaces an adapter in the registry.
func (r *Registry) Register(a HarnessAdapter) {
	if a == nil {
		return
	}
	id := a.ID()
	if _, exists := r.adapters[id]; !exists {
		r.order = append(r.order, id)
	}
	r.adapters[id] = a
}

// Get returns the adapter for id.
func (r *Registry) Get(id string) (HarnessAdapter, bool) {
	a, ok := r.adapters[id]
	return a, ok
}

// All returns all registered adapters in registration order.
func (r *Registry) All() []HarnessAdapter {
	out := make([]HarnessAdapter, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.adapters[id])
	}
	return out
}

// IDs returns all registered adapter IDs in registration order.
func (r *Registry) IDs() []string {
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

// DefaultRegistry creates a Registry pre-populated with built-in adapters:
// claude-code, antigravity, and codex.
func DefaultRegistry(paths store.Paths, inflight *store.InflightStore, extraModels map[string][]string) *Registry {
	cc := NewClaudeCodeAdapter(paths, inflight)
	if extras := extraModels[ClaudeHarnessID]; len(extras) > 0 {
		cc.ExtraModels = extras
	}
	agy := NewAntigravityAdapter(paths, inflight)
	if extras := extraModels[AgyHarnessID]; len(extras) > 0 {
		agy.ExtraModels = extras
	}
	codex := NewCodexAdapter(paths, inflight)
	if extras := extraModels[CodexHarnessID]; len(extras) > 0 {
		codex.ExtraModels = extras
	}
	return NewRegistry(cc, agy, codex)
}

// RegistryForConfig builds DefaultRegistry and registers any user-configured
// custom shell harnesses (type: "custom") from cfg in deterministic ID order.
func RegistryForConfig(paths store.Paths, inflight *store.InflightStore, cfg *config.Config) *Registry {
	extras := map[string][]string{}
	if cfg != nil {
		for id, hc := range cfg.Harnesses {
			extras[id] = hc.ExtraModels
		}
	}
	reg := DefaultRegistry(paths, inflight, extras)
	if cfg == nil {
		return reg
	}

	for _, id := range sortedMapKeys(cfg.Harnesses) {
		hc := cfg.Harnesses[id]
		if hc.Type == "custom" {
			reg.Register(NewCustomShellAdapter(id, hc, paths, inflight))
		}
	}
	return reg
}

// LoadModelCatalog reads ~/.local/state/model-buddy/models/<harness>.json.
// Returns (nil, nil) if the file does not exist or was written by a version
// whose catalogs are not trusted (see CatalogFormatVersion).
func LoadModelCatalog(paths store.Paths, harnessID string) (*ModelCatalogCache, error) {
	var cache ModelCatalogCache
	err := store.ReadJSON(paths.ModelsFile(harnessID), &cache)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if cache.FormatVersion != CatalogFormatVersion {
		return nil, nil
	}
	return &cache, nil
}

// SaveModelCatalog atomically writes ~/.local/state/model-buddy/models/<harness>.json.
func SaveModelCatalog(paths store.Paths, harnessID string, fetchedAt time.Time, models []ModelSpec, pools []PoolMeta) error {
	cache := ModelCatalogCache{
		FormatVersion: CatalogFormatVersion,
		HarnessID:     harnessID,
		FetchedAt:     fetchedAt.UTC(),
		Models:        models,
		Pools:         pools,
	}
	if cache.Models == nil {
		cache.Models = []ModelSpec{}
	}
	return store.AtomicWriteJSON(paths.ModelsFile(harnessID), cache, store.FilePerm)
}

// LoadUsageCache reads ~/.local/state/model-buddy/usage/<harness>.json.
// Returns (nil, nil) if the cache file does not exist.
func LoadUsageCache(paths store.Paths, harnessID string) (*UsageCache, error) {
	var cache UsageCache
	err := store.ReadJSON(paths.UsageFile(harnessID), &cache)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &cache, nil
}

// SaveUsageCache atomically writes ~/.local/state/model-buddy/usage/<harness>.json.
func SaveUsageCache(paths store.Paths, cache UsageCache) error {
	cache.FetchedAt = cache.FetchedAt.UTC()
	if cache.Pools == nil {
		cache.Pools = []PoolSnapshot{}
	}
	return store.AtomicWriteJSON(paths.UsageFile(cache.HarnessID), cache, store.FilePerm)
}

// CatalogHasModel reports whether modelID exists in discovered catalog (matching
// ModelSpec.ID or any value in ModelSpec.RawModelIDs) OR in extraModels.
func CatalogHasModel(catalog []ModelSpec, extraModels []string, modelID string) bool {
	for _, m := range catalog {
		if m.ID == modelID {
			return true
		}
		for _, raw := range m.RawModelIDs {
			if raw == modelID {
				return true
			}
		}
	}
	for _, extra := range extraModels {
		if extra == modelID {
			return true
		}
	}
	return false
}

// LookupModelLabel returns the human-friendly label for modelID in catalog, or modelID if absent.
func LookupModelLabel(catalog []ModelSpec, modelID string) string {
	for _, m := range catalog {
		if m.ID == modelID {
			if m.Label != "" {
				return m.Label
			}
			return m.ID
		}
		for _, raw := range m.RawModelIDs {
			if raw == modelID && m.Label != "" {
				return m.Label
			}
		}
	}
	return modelID
}

// ResolvePoolForModel resolves the quota pool ID for (harnessID, modelID) using
// the discovered catalog first, then deterministic harness-specific fallback rules.
func ResolvePoolForModel(harnessID, modelID string, catalog []ModelSpec) string {
	for _, m := range catalog {
		if m.ID == modelID && m.PoolID != "" {
			return m.PoolID
		}
		for _, raw := range m.RawModelIDs {
			if raw == modelID && m.PoolID != "" {
				return m.PoolID
			}
		}
	}
	switch harnessID {
	case ClaudeHarnessID:
		return ClaudePoolID
	case AgyHarnessID:
		return fallbackAgyPoolForModel(modelID)
	case CodexHarnessID:
		return CodexPoolID
	default:
		return harnessID + "-main"
	}
}

func clampPct(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
