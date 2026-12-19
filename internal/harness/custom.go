package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/config"
	"github.com/crathgeb/model-buddy/internal/store"
)

const (
	CustomDefaultTimeout = 10 * time.Second
	CustomUsageSource    = "custom-shell"
	CustomFreshTTL       = 60 * time.Second
)

// CustomShellAdapter integrates any user-configured CLI harness whose discover_cmd
// and usage_cmd return standard JSON catalog and quota pool payloads.
type CustomShellAdapter struct {
	id          string
	displayName string
	binary      string
	discoverCmd string
	usageCmd    string
	sourceLabel string
	defaultPool string
	modelFlag   string
	effortFlag  string
	timeout     time.Duration
	extraModels []string

	Paths     store.Paths
	Inflight  *store.InflightStore
	Now       func() time.Time
	ExecShell func(ctx context.Context, command string) ([]byte, error)
}

// NewCustomShellAdapter constructs a CustomShellAdapter from a config.HarnessConfig entry.
func NewCustomShellAdapter(id string, cfg config.HarnessConfig, paths store.Paths, inflight *store.InflightStore) *CustomShellAdapter {
	displayName := strings.TrimSpace(cfg.DisplayName)
	if displayName == "" {
		displayName = id
	}
	binary := strings.TrimSpace(cfg.Binary)
	if binary == "" {
		binary = id
	}
	defaultPool := strings.TrimSpace(cfg.DefaultPool)
	if defaultPool == "" {
		defaultPool = id + "-main"
	}
	modelFlag := strings.TrimSpace(cfg.ModelFlag)
	if modelFlag == "" {
		modelFlag = "--model"
	}
	effortFlag := strings.TrimSpace(cfg.EffortFlag)
	if effortFlag == "" {
		effortFlag = "--effort"
	}
	sourceLabel := strings.TrimSpace(cfg.SourceLabel)
	if sourceLabel == "" {
		if cmd := strings.TrimSpace(cfg.UsageCmd); cmd != "" {
			sourceLabel = cmd
		} else {
			sourceLabel = "custom shell adapter"
		}
	}
	timeout := CustomDefaultTimeout
	if cfg.TimeoutMS > 0 {
		timeout = time.Duration(cfg.TimeoutMS) * time.Millisecond
	}

	extras := make([]string, len(cfg.ExtraModels))
	copy(extras, cfg.ExtraModels)

	return &CustomShellAdapter{
		id:          id,
		displayName: displayName,
		binary:      binary,
		discoverCmd: strings.TrimSpace(cfg.DiscoverCmd),
		usageCmd:    strings.TrimSpace(cfg.UsageCmd),
		sourceLabel: sourceLabel,
		defaultPool: defaultPool,
		modelFlag:   modelFlag,
		effortFlag:  effortFlag,
		timeout:     timeout,
		extraModels: extras,
		Paths:       paths,
		Inflight:    inflight,
		Now:         time.Now,
		ExecShell:   defaultExecShell,
	}
}

func defaultExecShell(ctx context.Context, command string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.WaitDelay = 200 * time.Millisecond
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("command timed out: %w", ctx.Err())
		}
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("command failed: %w: %s", err, errMsg)
		}
		return nil, fmt.Errorf("command failed: %w", err)
	}
	return stdout.Bytes(), nil
}

func (c *CustomShellAdapter) ID() string          { return c.id }
func (c *CustomShellAdapter) DisplayName() string { return c.displayName }
func (c *CustomShellAdapter) Binary() string      { return c.binary }
func (c *CustomShellAdapter) SourceLabel() string { return c.sourceLabel }
func (c *CustomShellAdapter) DiscoveryCmd() string {
	if c.discoverCmd != "" {
		return c.discoverCmd
	}
	return "custom"
}

func (c *CustomShellAdapter) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func (c *CustomShellAdapter) runShell(ctx context.Context, command string) ([]byte, error) {
	runCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	execFn := c.ExecShell
	if execFn == nil {
		execFn = defaultExecShell
	}
	return execFn(runCtx, command)
}

type customCatalogPayload struct {
	Models []ModelSpec `json:"models"`
	Pools  []PoolMeta  `json:"pools"`
}

// DiscoverModels executes discover_cmd (if configured), parses JSON catalog output,
// appends extra_models, persists the cached catalog, and returns models & pools.
func (c *CustomShellAdapter) DiscoverModels(ctx context.Context) ([]ModelSpec, []PoolMeta, error) {
	var models []ModelSpec
	var pools []PoolMeta

	if c.discoverCmd != "" {
		out, err := c.runShell(ctx, c.discoverCmd)
		if err != nil {
			return nil, nil, fmt.Errorf("custom harness %s discover_cmd: %w", c.id, err)
		}
		parsedModels, parsedPools, err := parseCustomCatalog(out, c.defaultPool)
		if err != nil {
			return nil, nil, fmt.Errorf("custom harness %s discover_cmd json: %w", c.id, err)
		}
		models = parsedModels
		pools = parsedPools
	}

	seen := make(map[string]bool, len(models))
	for _, m := range models {
		seen[m.ID] = true
	}
	for _, extra := range c.extraModels {
		extra = strings.TrimSpace(extra)
		if extra == "" || seen[extra] {
			continue
		}
		seen[extra] = true
		models = append(models, ModelSpec{
			ID:      extra,
			Label:   extra,
			PoolID:  c.defaultPool,
			Efforts: []string{},
		})
	}

	if len(pools) == 0 {
		pools = derivePoolsFromModels(models, c.defaultPool, c.displayName+" Pool")
	}

	if len(models) > 0 {
		_ = SaveModelCatalog(c.Paths, c.id, c.now(), models, pools)
	}
	return models, pools, nil
}

// FetchQuota executes usage_cmd, parses standard JSON usage snapshots, saves to
// usage/<id>.json, and prunes superseded in-flight reservations.
func (c *CustomShellAdapter) FetchQuota(ctx context.Context) ([]PoolSnapshot, error) {
	if c.usageCmd == "" {
		return []PoolSnapshot{c.failOpenSnapshot()}, nil
	}

	out, err := c.runShell(ctx, c.usageCmd)
	if err != nil {
		return nil, fmt.Errorf("custom harness %s usage_cmd: %w", c.id, err)
	}

	fetchedAt := c.now()
	snaps, err := parseCustomUsage(out, c.id, c.defaultPool, c.displayName+" Pool", fetchedAt)
	if err != nil {
		return nil, fmt.Errorf("custom harness %s usage_cmd json: %w", c.id, err)
	}

	_ = SaveUsageCache(c.Paths, UsageCache{
		HarnessID: c.id,
		FetchedAt: fetchedAt,
		Pools:     snaps,
	})

	if c.Inflight != nil {
		poolsFetched := make(map[string]time.Time, len(snaps))
		for _, s := range snaps {
			poolsFetched[s.PoolID] = fetchedAt
		}
		_, _ = c.Inflight.PruneSuperseded(c.id, poolsFetched)
	}

	return snaps, nil
}

// FetchQuotaWithMode provides short-TTL caching and clean fail-open semantics on
// timeout, non-zero exit code, or malformed JSON.
func (c *CustomShellAdapter) FetchQuotaWithMode(ctx context.Context, mode QuotaFetchMode) (QuotaFetchResult, error) {
	if c.usageCmd == "" {
		return QuotaFetchResult{
			Snapshots: []PoolSnapshot{c.failOpenSnapshot()},
			Warnings:  []string{fmt.Sprintf("custom harness %q has no usage_cmd configured; failing open", c.id)},
		}, nil
	}

	now := c.now()
	cache, cacheErr := LoadUsageCache(c.Paths, c.id)
	hasCache := cacheErr == nil && cache != nil && !cache.FetchedAt.IsZero() && len(cache.Pools) > 0

	if mode == QuotaModeSWR && hasCache {
		age := now.Sub(cache.FetchedAt)
		if age >= 0 && age <= CustomFreshTTL {
			return QuotaFetchResult{
				Snapshots: cloneSnapshots(cache.Pools, false),
				FromCache: true,
			}, nil
		}
	}

	snaps, err := c.FetchQuota(ctx)
	if err == nil {
		return QuotaFetchResult{
			Snapshots: snaps,
			FromCache: false,
		}, nil
	}

	if hasCache {
		return QuotaFetchResult{
			Snapshots: cloneSnapshots(cache.Pools, true),
			FromCache: true,
			Warnings: []string{
				fmt.Sprintf("%v; using stale cached snapshot from %s", err, cache.FetchedAt.Format(time.RFC3339)),
			},
		}, nil
	}

	return QuotaFetchResult{
		Snapshots: []PoolSnapshot{c.failOpenSnapshot()},
		Warnings: []string{
			fmt.Sprintf("%v; failing open", err),
		},
	}, nil
}

// FormatCLIArgs returns CLI flags for invoking the custom harness binary.
func (c *CustomShellAdapter) FormatCLIArgs(model string, effort string, catalog []ModelSpec) []string {
	if effort != "" {
		for _, m := range catalog {
			if m.ID == model {
				if rawID, ok := m.RawModelIDs[effort]; ok && rawID != "" {
					return []string{c.modelFlag, rawID}
				}
				break
			}
		}
		return []string{c.modelFlag, model, c.effortFlag, effort}
	}
	return []string{c.modelFlag, model}
}

func (c *CustomShellAdapter) failOpenSnapshot() PoolSnapshot {
	return PoolSnapshot{
		HarnessID: c.id,
		PoolID:    c.defaultPool,
		PoolLabel: c.displayName + " Pool",
		Source:    "none",
		Stale:     true,
	}
}

func parseCustomCatalog(raw []byte, defaultPool string) ([]ModelSpec, []PoolMeta, error) {
	cleaned := bytes.TrimSpace(raw)
	if len(cleaned) == 0 {
		return nil, nil, errors.New("empty catalog output")
	}

	var payload customCatalogPayload
	if cleaned[0] == '[' {
		if err := json.Unmarshal(cleaned, &payload.Models); err != nil {
			return nil, nil, err
		}
	} else {
		if err := json.Unmarshal(cleaned, &payload); err != nil {
			return nil, nil, err
		}
	}

	seen := make(map[string]bool, len(payload.Models))
	models := make([]ModelSpec, 0, len(payload.Models))
	for _, m := range payload.Models {
		m.ID = strings.TrimSpace(m.ID)
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		m.Label = strings.TrimSpace(m.Label)
		if m.Label == "" {
			m.Label = m.ID
		}
		m.PoolID = strings.TrimSpace(m.PoolID)
		if m.PoolID == "" {
			m.PoolID = defaultPool
		}
		if m.Efforts == nil {
			m.Efforts = []string{}
		}
		models = append(models, m)
	}

	pools := make([]PoolMeta, 0, len(payload.Pools))
	seenPools := make(map[string]bool, len(payload.Pools))
	for _, p := range payload.Pools {
		p.ID = strings.TrimSpace(p.ID)
		if p.ID == "" || seenPools[p.ID] {
			continue
		}
		seenPools[p.ID] = true
		p.Label = strings.TrimSpace(p.Label)
		if p.Label == "" {
			p.Label = p.ID
		}
		pools = append(pools, p)
	}

	return models, pools, nil
}

type customUsageEntry struct {
	PoolID         string   `json:"pool_id"`
	ID             string   `json:"id"`
	PoolLabel      string   `json:"pool_label"`
	Label          string   `json:"label"`
	WeeklyUsedPct  *float64 `json:"weekly_used_pct"`
	UsedPct        *float64 `json:"used_pct"`
	WeeklyResetAt  string   `json:"weekly_reset_at"`
	ResetAt        string   `json:"reset_at"`
	Burst5hPct     float64  `json:"burst_5h_pct"`
	Burst5hResetAt string   `json:"burst_5h_reset_at"`
}

type customUsageEnvelope struct {
	Pools []customUsageEntry `json:"pools"`
}

func parseCustomUsage(raw []byte, harnessID, defaultPool, defaultPoolLabel string, fetchedAt time.Time) ([]PoolSnapshot, error) {
	cleaned := bytes.TrimSpace(raw)
	if len(cleaned) == 0 {
		return nil, errors.New("empty usage output")
	}

	var entries []customUsageEntry
	if cleaned[0] == '[' {
		if err := json.Unmarshal(cleaned, &entries); err != nil {
			return nil, err
		}
	} else {
		var env customUsageEnvelope
		if err := json.Unmarshal(cleaned, &env); err != nil {
			return nil, err
		}
		if env.Pools != nil {
			entries = env.Pools
		} else {
			var single customUsageEntry
			if err := json.Unmarshal(cleaned, &single); err != nil {
				return nil, err
			}
			// Require at least one recognized usage field when parsing single-object root.
			if single.PoolID == "" && single.ID == "" && single.WeeklyUsedPct == nil && single.UsedPct == nil && single.Burst5hPct == 0 {
				return nil, errors.New("usage JSON missing pools array or usage fields")
			}
			entries = []customUsageEntry{single}
		}
	}

	if len(entries) == 0 {
		return nil, errors.New("usage JSON returned zero pools")
	}

	snaps := make([]PoolSnapshot, 0, len(entries))
	for _, e := range entries {
		poolID := strings.TrimSpace(e.PoolID)
		if poolID == "" {
			poolID = strings.TrimSpace(e.ID)
		}
		if poolID == "" {
			poolID = defaultPool
		}
		poolLabel := strings.TrimSpace(e.PoolLabel)
		if poolLabel == "" {
			poolLabel = strings.TrimSpace(e.Label)
		}
		if poolLabel == "" {
			if poolID == defaultPool {
				poolLabel = defaultPoolLabel
			} else {
				poolLabel = poolID
			}
		}

		var weeklyPct float64
		if e.WeeklyUsedPct != nil {
			weeklyPct = *e.WeeklyUsedPct
		} else if e.UsedPct != nil {
			weeklyPct = *e.UsedPct
		}

		weeklyResetStr := strings.TrimSpace(e.WeeklyResetAt)
		if weeklyResetStr == "" {
			weeklyResetStr = strings.TrimSpace(e.ResetAt)
		}
		var weeklyResetAt *time.Time
		if weeklyResetStr != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, weeklyResetStr); err == nil {
				t := parsed.UTC()
				if !fetchedAt.After(t) {
					weeklyResetAt = &t
				} else {
					weeklyPct = 0
				}
			}
		}

		burstPct := clampPct(e.Burst5hPct)
		var burstResetAt *time.Time
		if burstStr := strings.TrimSpace(e.Burst5hResetAt); burstStr != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, burstStr); err == nil {
				t := parsed.UTC()
				if !fetchedAt.After(t) {
					burstResetAt = &t
				} else {
					burstPct = 0
				}
			}
		}

		snaps = append(snaps, PoolSnapshot{
			HarnessID:      harnessID,
			PoolID:         poolID,
			PoolLabel:      poolLabel,
			WeeklyUsedPct:  clampPct(weeklyPct),
			WeeklyResetAt:  weeklyResetAt,
			Burst5hPct:     burstPct,
			Burst5hResetAt: burstResetAt,
			FetchedAt:      fetchedAt.UTC(),
			Source:         CustomUsageSource,
			Stale:          false,
		})
	}

	return snaps, nil
}

func derivePoolsFromModels(models []ModelSpec, defaultPool, defaultLabel string) []PoolMeta {
	seen := map[string]bool{}
	var pools []PoolMeta
	for _, m := range models {
		pid := strings.TrimSpace(m.PoolID)
		if pid == "" || seen[pid] {
			continue
		}
		seen[pid] = true
		label := pid
		if pid == defaultPool {
			label = defaultLabel
		}
		pools = append(pools, PoolMeta{ID: pid, Label: label})
	}
	if len(pools) == 0 {
		pools = append(pools, PoolMeta{ID: defaultPool, Label: defaultLabel})
	}
	return pools
}
