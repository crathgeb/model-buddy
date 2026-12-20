package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/crathgeb/model-buddy/internal/store"
)

const (
	CodexHarnessID       = "codex"
	CodexPoolID          = "codex-main"
	CodexPoolLabel       = "Codex CLI Pool"
	CodexFreshTTL        = 60 * time.Second
	CodexSWRWindow       = 30 * time.Minute
	CodexCmdTimeout      = 10 * time.Second
	CodexStaleAfter      = 6 * time.Hour
	CodexSourceAppServer = "codex-app-server"
	CodexSourceJSONL     = "codex-jsonl"

	maxCodexSessionFiles = 25
	maxCodexLineBytes    = 4 * 1024 * 1024  // 4 MiB per JSONL line
	maxCodexRPCBytes     = 16 * 1024 * 1024 // 16 MiB per JSON-RPC response line
	maxCodexModelPages   = 25
	codexGracefulWait    = 2 * time.Second
)

// CodexRPCFunc executes a single JSON-RPC method against `codex app-server`.
type CodexRPCFunc func(ctx context.Context, method string, params any) (json.RawMessage, error)

// CodexAdapter integrates OpenAI Codex CLI via live `codex app-server --stdio`
// JSON-RPC 2.0 queries (with SWR caching and cross-process flock deduplication),
// degrading gracefully to ~/.codex/sessions/ JSONL rate_limits parsing, stale
// cache, or fail-open when the app-server is unavailable.
type CodexAdapter struct {
	Paths        store.Paths
	Inflight     *store.InflightStore
	SessionsDir  string
	ExtraModels  []string
	BinaryPath   string
	Now          func() time.Time
	RPCCall      CodexRPCFunc
	SpawnRefresh func(harnessID string) error
}

// NewCodexAdapter constructs a CodexAdapter with default `codex` binary path,
// detached SWR refresh spawner, and ~/.codex/sessions fallback directory.
func NewCodexAdapter(paths store.Paths, inflight *store.InflightStore) *CodexAdapter {
	home, _ := os.UserHomeDir()
	sessionsDir := ""
	if home != "" {
		sessionsDir = filepath.Join(home, ".codex", "sessions")
	}
	return &CodexAdapter{
		Paths:        paths,
		Inflight:     inflight,
		SessionsDir:  sessionsDir,
		BinaryPath:   "codex",
		Now:          time.Now,
		SpawnRefresh: SpawnDetachedRefresh,
	}
}

func (c *CodexAdapter) ID() string          { return CodexHarnessID }
func (c *CodexAdapter) DisplayName() string { return "Codex CLI" }
func (c *CodexAdapter) Binary() string      { return "codex" }
func (c *CodexAdapter) SourceLabel() string { return "codex app-server (JSONL fallback)" }
func (c *CodexAdapter) DiscoveryCmd() string {
	return "codex app-server --stdio"
}

func (c *CodexAdapter) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func (c *CodexAdapter) binaryPath() string {
	if strings.TrimSpace(c.BinaryPath) != "" {
		return c.BinaryPath
	}
	return "codex"
}

func (c *CodexAdapter) withAppServer(ctx context.Context, fn func(ctx context.Context, call CodexRPCFunc) error) error {
	runCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		runCtx, cancel = context.WithTimeout(ctx, CodexCmdTimeout)
	} else {
		runCtx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	if c.RPCCall != nil {
		return fn(runCtx, c.RPCCall)
	}
	return runCodexAppServerSession(runCtx, cancel, c.binaryPath(), fn)
}

// DiscoverModels queries `model/list` (including cursor pagination) over
// `codex app-server --stdio`, skips hidden models, preserves advertised
// reasoning effort ordering, merges extra_models, and persists models/codex.json.
// If live discovery fails, degrades gracefully to cached models/codex.json or
// baseline + observed ~/.codex/sessions models + extra_models.
func (c *CodexAdapter) DiscoverModels(ctx context.Context) ([]ModelSpec, []PoolMeta, error) {
	pools := []PoolMeta{
		{ID: CodexPoolID, Label: CodexPoolLabel},
	}

	models, err := c.discoverModelsLive(ctx)
	if err == nil && len(models) > 0 {
		models = c.appendExtraModels(models)
		_ = SaveModelCatalog(c.Paths, c.ID(), c.now(), models, pools)
		return models, pools, nil
	}

	// Degrade gracefully when live codex app-server is unavailable:
	// 1. Prefer previously cached models/codex.json if non-empty.
	if cached, cErr := LoadModelCatalog(c.Paths, c.ID()); cErr == nil && cached != nil && len(cached.Models) > 0 {
		out := make([]ModelSpec, len(cached.Models))
		copy(out, cached.Models)
		out = c.appendExtraModels(out)
		cachedPools := cached.Pools
		if len(cachedPools) == 0 {
			cachedPools = pools
		}
		return out, cachedPools, nil
	}

	// 2. Fall back to baseline + observed ~/.codex/sessions models + extra_models.
	fallback := c.fallbackBaselineModels()
	return fallback, pools, nil
}

func (c *CodexAdapter) discoverModelsLive(ctx context.Context) ([]ModelSpec, error) {
	var models []ModelSpec
	seen := make(map[string]bool)

	err := c.withAppServer(ctx, func(sCtx context.Context, call CodexRPCFunc) error {
		var cursor string
		seenCursors := make(map[string]bool)

		for page := 0; page < maxCodexModelPages; page++ {
			params := map[string]any{}
			if cursor != "" {
				params["cursor"] = cursor
			}

			raw, err := call(sCtx, "model/list", params)
			if err != nil {
				return err
			}

			var resp codexModelListResult
			if err := json.Unmarshal(raw, &resp); err != nil {
				return fmt.Errorf("parse codex model/list response: %w", err)
			}

			for _, item := range resp.Data {
				if item.Hidden {
					continue
				}
				id := strings.TrimSpace(item.Model)
				if id == "" {
					id = strings.TrimSpace(item.ID)
				}
				if id == "" || seen[id] {
					continue
				}
				seen[id] = true

				label := strings.TrimSpace(item.DisplayName)
				if label == "" {
					label = codexModelLabel(id)
				}

				efforts := make([]string, 0, len(item.SupportedReasoningEfforts))
				seenEff := make(map[string]bool, len(item.SupportedReasoningEfforts))
				for _, e := range item.SupportedReasoningEfforts {
					eff := strings.TrimSpace(e.ReasoningEffort)
					if eff == "" || seenEff[eff] {
						continue
					}
					seenEff[eff] = true
					efforts = append(efforts, eff)
				}

				models = append(models, ModelSpec{
					ID:      id,
					Label:   label,
					PoolID:  CodexPoolID,
					Efforts: efforts,
				})
			}

			nextCursor := strings.TrimSpace(resp.NextCursor)
			if nextCursor == "" || seenCursors[nextCursor] {
				break
			}
			seenCursors[nextCursor] = true
			cursor = nextCursor
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, errors.New("codex model/list returned zero visible models")
	}
	return models, nil
}

func (c *CodexAdapter) appendExtraModels(models []ModelSpec) []ModelSpec {
	seen := make(map[string]bool, len(models))
	for _, m := range models {
		seen[m.ID] = true
	}
	for _, extra := range c.ExtraModels {
		extra = strings.TrimSpace(extra)
		if extra == "" || seen[extra] {
			continue
		}
		seen[extra] = true
		models = append(models, ModelSpec{
			ID:      extra,
			Label:   codexModelLabel(extra),
			PoolID:  CodexPoolID,
			Efforts: codexEffortsForModel(extra),
		})
	}
	return models
}

func (c *CodexAdapter) fallbackBaselineModels() []ModelSpec {
	models := []ModelSpec{
		{
			ID:      "gpt-5.3-codex",
			Label:   "GPT-5.3 Codex",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high", "xhigh"},
		},
		{
			ID:      "gpt-5.2-codex",
			Label:   "GPT-5.2 Codex",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high", "xhigh"},
		},
		{
			ID:      "gpt-5.1-codex",
			Label:   "GPT-5.1 Codex",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high"},
		},
		{
			ID:      "gpt-5.1-codex-mini",
			Label:   "GPT-5.1 Codex Mini",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high"},
		},
		{
			ID:      "o3",
			Label:   "o3",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high"},
		},
		{
			ID:      "o4-mini",
			Label:   "o4-mini",
			PoolID:  CodexPoolID,
			Efforts: []string{"low", "medium", "high"},
		},
	}

	seen := make(map[string]bool, len(models))
	for _, m := range models {
		seen[m.ID] = true
	}

	observed := c.scanObservedSessionModels()
	if usage, err := LoadUsageCache(c.Paths, c.ID()); err == nil && usage != nil {
		if obs := strings.TrimSpace(usage.ObservedModelID); obs != "" {
			observed = append(observed, obs)
		}
	}

	sort.Strings(observed)
	for _, id := range observed {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, ModelSpec{
			ID:      id,
			Label:   codexModelLabel(id),
			PoolID:  CodexPoolID,
			Efforts: codexEffortsForModel(id),
		})
	}

	return c.appendExtraModels(models)
}

// FetchQuota performs a live `account/rateLimits/read` RPC against
// `codex app-server --stdio`, rolls over expired reset timestamps, sets
// Source="codex-app-server", and atomically persists usage/codex.json without
// deleting active in-flight reservations.
func (c *CodexAdapter) FetchQuota(ctx context.Context) ([]PoolSnapshot, error) {
	var raw json.RawMessage
	err := c.withAppServer(ctx, func(sCtx context.Context, call CodexRPCFunc) error {
		var callErr error
		raw, callErr = call(sCtx, "account/rateLimits/read", nil)
		return callErr
	})
	if err != nil {
		return nil, err
	}

	fetchedAt := c.now()
	snap, err := parseCodexAppServerRateLimits(raw, fetchedAt)
	if err != nil {
		return nil, err
	}
	snap = applyCodexWindowRollover(snap, fetchedAt)

	cache := UsageCache{
		HarnessID: c.ID(),
		FetchedAt: fetchedAt,
		Pools:     []PoolSnapshot{snap},
	}
	if err := SaveUsageCache(c.Paths, cache); err != nil {
		return []PoolSnapshot{snap}, err
	}
	return []PoolSnapshot{snap}, nil
}

// FetchQuotaWithMode implements SWR caching with cross-process flock
// (`refresh-codex.lock`) mirroring AntigravityAdapter:
//   - Fresh (age <= 60s): return cached snapshots (with rollover) without spawning codex.
//   - SWR (60s < age <= 30m): return cached snapshots (with rollover) and spawn detached `_refresh --harness codex`.
//   - Expired (age > 30m or missing) or QuotaModeFresh: acquire lock, re-check cache, run live RPC.
//   - On live RPC failure: (1) fallback to ~/.codex/sessions/**/*.jsonl rate_limits,
//     (2) else stale usage/codex.json cache, (3) else fail open (Source="none", Stale=true).
func (c *CodexAdapter) FetchQuotaWithMode(ctx context.Context, mode QuotaFetchMode) (QuotaFetchResult, error) {
	now := c.now()
	cache, cacheErr := LoadUsageCache(c.Paths, c.ID())
	hasCache := cacheErr == nil && cache != nil && !cache.FetchedAt.IsZero() && len(cache.Pools) > 0

	if mode == QuotaModeSWR && hasCache {
		age := now.Sub(cache.FetchedAt)
		if age < 0 {
			age = 0
		}
		if age <= CodexFreshTTL {
			snaps := rolloverCodexSnapshots(cloneSnapshots(cache.Pools, false), now)
			return QuotaFetchResult{
				Snapshots: snaps,
				FromCache: true,
			}, nil
		}
		if age <= CodexSWRWindow {
			snaps := rolloverCodexSnapshots(cloneSnapshots(cache.Pools, false), now)
			res := QuotaFetchResult{
				Snapshots: snaps,
				FromCache: true,
			}
			spawnFn := c.SpawnRefresh
			if spawnFn == nil {
				spawnFn = SpawnDetachedRefresh
			}
			if err := spawnFn(c.ID()); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("codex background refresh spawn failed: %v", err))
			} else {
				res.SpawnedSWR = true
			}
			return res, nil
		}
	}

	syncFetch := func() QuotaFetchResult {
		curNow := c.now()
		curCache := cache
		curHasCache := hasCache
		if latest, lErr := LoadUsageCache(c.Paths, c.ID()); lErr == nil && latest != nil && !latest.FetchedAt.IsZero() && len(latest.Pools) > 0 {
			curCache = latest
			curHasCache = true
			if mode == QuotaModeSWR {
				age := curNow.Sub(latest.FetchedAt)
				if age < 0 {
					age = 0
				}
				if age <= CodexFreshTTL {
					return QuotaFetchResult{
						Snapshots: rolloverCodexSnapshots(cloneSnapshots(latest.Pools, false), curNow),
						FromCache: true,
					}
				}
			}
		}

		snaps, err := c.FetchQuota(ctx)
		if err == nil {
			return QuotaFetchResult{
				Snapshots: snaps,
				FromCache: false,
			}
		}

		// Fallback (1): ~/.codex/sessions/**/*.jsonl rate_limits.
		if entry, _, found, jErr := c.readLatestSessionRateLimits(); jErr == nil && found {
			snap := PoolSnapshot{
				HarnessID:      c.ID(),
				PoolID:         CodexPoolID,
				PoolLabel:      CodexPoolLabel,
				WeeklyUsedPct:  clampPct(entry.weeklyUsedPct),
				WeeklyResetAt:  entry.weeklyResetAt,
				Burst5hPct:     clampPct(entry.burst5hPct),
				Burst5hResetAt: entry.burst5hResetAt,
				FetchedAt:      entry.fetchedAt.UTC(),
				Source:         CodexSourceJSONL,
				Stale:          entry.fetchedAt.IsZero() || curNow.Sub(entry.fetchedAt) > CodexStaleAfter,
			}
			snap = applyCodexWindowRollover(snap, curNow)
			warnings := []string{
				fmt.Sprintf("codex app-server quota refresh failed (%v); falling back to ~/.codex/sessions JSONL", err),
			}
			if snap.Stale {
				warnings = append(warnings, fmt.Sprintf("codex session quota telemetry is stale (last updated %s)", snap.FetchedAt.Format(time.RFC3339)))
			}
			return QuotaFetchResult{
				Snapshots: []PoolSnapshot{snap},
				FromCache: true,
				Warnings:  warnings,
			}
		}

		// Fallback (2): stale usage/codex.json cache.
		if curHasCache {
			staleSnaps := rolloverCodexSnapshots(cloneSnapshots(curCache.Pools, true), curNow)
			return QuotaFetchResult{
				Snapshots: staleSnaps,
				FromCache: true,
				Warnings: []string{
					fmt.Sprintf("codex app-server quota refresh failed (%v); using stale cached snapshot from %s", err, curCache.FetchedAt.Format(time.RFC3339)),
				},
			}
		}

		// Fallback (3): fail open.
		return QuotaFetchResult{
			Snapshots: []PoolSnapshot{
				{
					HarnessID: c.ID(),
					PoolID:    CodexPoolID,
					PoolLabel: CodexPoolLabel,
					Source:    "none",
					Stale:     true,
				},
			},
			Warnings: []string{
				fmt.Sprintf("codex quota telemetry unavailable (%v); run 'model-buddy setup codex' to verify codex app-server", err),
			},
		}
	}

	if c.Paths.StateDir != "" {
		var lockedRes QuotaFetchResult
		lockErr := store.WithFileLock(c.Paths.RefreshLockFile(c.ID()), func() error {
			lockedRes = syncFetch()
			return nil
		})
		if lockErr == nil {
			return lockedRes, nil
		}
	}

	return syncFetch(), nil
}

// FormatCLIArgs returns CLI flags for invoking `codex`.
func (c *CodexAdapter) FormatCLIArgs(model string, effort string, catalog []ModelSpec) []string {
	if effort != "" {
		for _, m := range catalog {
			if m.ID == model {
				if rawID, ok := m.RawModelIDs[effort]; ok && rawID != "" {
					return []string{"--model", rawID}
				}
				break
			}
		}
		return []string{"--model", model, "-c", "model_reasoning_effort=" + effort}
	}
	return []string{"--model", model}
}

// =========================================================================
// codex app-server --stdio JSON-RPC 2.0 client
// =========================================================================

type codexRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type codexRPCNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
}

type codexRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type codexRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *codexRPCError  `json:"error"`
}

type codexStdioClient struct {
	stdin  io.Writer
	reader *bufio.Reader
	nextID int64
}

func newCodexStdioClient(stdin io.Writer, stdout io.Reader) *codexStdioClient {
	return &codexStdioClient{
		stdin:  stdin,
		reader: bufio.NewReaderSize(stdout, 64*1024),
		nextID: 1,
	}
}

func (cl *codexStdioClient) writeJSONLine(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal codex json-rpc message: %w", err)
	}
	data = append(data, '\n')
	_, err = cl.stdin.Write(data)
	if err != nil {
		return fmt.Errorf("write codex json-rpc message: %w", err)
	}
	return nil
}

func (cl *codexStdioClient) readResponseForID(wantID int64, method string) (json.RawMessage, error) {
	for {
		line, err := readBoundedLine(cl.reader, maxCodexRPCBytes)
		if err != nil {
			if errors.Is(err, io.EOF) && len(bytesTrimSpace(line)) == 0 {
				return nil, fmt.Errorf("codex app-server closed stdout before responding to %s", method)
			}
			if !errors.Is(err, io.EOF) {
				return nil, fmt.Errorf("read codex app-server response for %s: %w", method, err)
			}
		}

		trimmed := bytesTrimSpace(line)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			if errors.Is(err, io.EOF) {
				return nil, fmt.Errorf("codex app-server closed stdout before responding to %s", method)
			}
			continue
		}

		var resp codexRPCResponse
		if uErr := json.Unmarshal(trimmed, &resp); uErr != nil {
			if errors.Is(err, io.EOF) {
				return nil, fmt.Errorf("codex app-server closed stdout before responding to %s", method)
			}
			continue
		}

		id, ok := parseRPCID(resp.ID)
		if !ok || id != wantID {
			if errors.Is(err, io.EOF) {
				return nil, fmt.Errorf("codex app-server closed stdout before responding to %s", method)
			}
			continue
		}

		if resp.Error != nil {
			return nil, fmt.Errorf("codex app-server %s rpc error %d: %s", method, resp.Error.Code, resp.Error.Message)
		}
		return resp.Result, nil
	}
}

func (cl *codexStdioClient) handshake() error {
	id := cl.nextID
	cl.nextID++

	initReq := codexRPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  "initialize",
		Params: map[string]any{
			"clientInfo": map[string]string{
				"name":    "model-buddy",
				"version": "0.2.0",
			},
		},
	}
	if err := cl.writeJSONLine(initReq); err != nil {
		return err
	}
	if _, err := cl.readResponseForID(id, "initialize"); err != nil {
		return err
	}
	return cl.writeJSONLine(codexRPCNotification{
		JSONRPC: "2.0",
		Method:  "initialized",
	})
}

func (cl *codexStdioClient) call(_ context.Context, method string, params any) (json.RawMessage, error) {
	id := cl.nextID
	cl.nextID++

	req := codexRPCRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}
	if err := cl.writeJSONLine(req); err != nil {
		return nil, err
	}
	return cl.readResponseForID(id, method)
}

func runCodexAppServerSession(
	runCtx context.Context,
	cancel context.CancelFunc,
	binary string,
	fn func(ctx context.Context, call CodexRPCFunc) error,
) error {
	cmd := exec.CommandContext(runCtx, binary, "app-server", "--stdio")
	cmd.WaitDelay = codexGracefulWait

	var stderrBuf boundedBuffer
	stderrBuf.max = 16 * 1024
	cmd.Stderr = &stderrBuf

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("codex app-server stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("codex app-server stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return fmt.Errorf("start %s app-server --stdio: %w", binary, err)
	}

	client := newCodexStdioClient(stdin, stdout)

	callErr := client.handshake()
	if callErr == nil {
		callErr = fn(runCtx, client.call)
	}

	_ = stdin.Close()

	if callErr != nil {
		cancel()
		_ = cmd.Wait()
		if runCtx.Err() != nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("codex app-server timed out: %w", runCtx.Err())
		}
		if stderrMsg := strings.TrimSpace(stderrBuf.String()); stderrMsg != "" {
			return fmt.Errorf("%w (stderr: %s)", callErr, stderrMsg)
		}
		return callErr
	}

	// Clean graceful shutdown: wait briefly for EOF exit, then cancel if stuck.
	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()
	select {
	case <-waitDone:
	case <-time.After(codexGracefulWait):
		cancel()
		<-waitDone
	}
	return nil
}

func parseRPCID(raw json.RawMessage) (int64, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, false
	}
	if id, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return id, true
	}
	// Tolerate float-formatted integer IDs (e.g. 1.0).
	if f, err := strconv.ParseFloat(trimmed, 64); err == nil && float64(int64(f)) == f {
		return int64(f), true
	}
	return 0, false
}

func readBoundedLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf []byte
	for {
		frag, isPrefix, err := r.ReadLine()
		if len(frag) > 0 {
			if len(buf)+len(frag) > maxBytes {
				return nil, fmt.Errorf("json-rpc line exceeded %d byte limit", maxBytes)
			}
			buf = append(buf, frag...)
		}
		if err != nil {
			return buf, err
		}
		if !isPrefix {
			return buf, nil
		}
	}
}

type boundedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	if b.max > 0 {
		rem := b.max - b.buf.Len()
		if rem <= 0 {
			return origLen, nil
		}
		if len(p) > rem {
			p = p[:rem]
		}
	}
	_, _ = b.buf.Write(p)
	return origLen, nil
}

func (b *boundedBuffer) String() string {
	return b.buf.String()
}

// =========================================================================
// codex app-server response schemas & parsing
// =========================================================================

type codexModelListResult struct {
	Data       []codexModelListItem `json:"data"`
	NextCursor string               `json:"nextCursor"`
}

type codexModelListItem struct {
	ID                        string                    `json:"id"`
	Model                     string                    `json:"model"`
	DisplayName               string                    `json:"displayName"`
	Hidden                    bool                      `json:"hidden"`
	IsDefault                 bool                      `json:"isDefault"`
	DefaultReasoningEffort    string                    `json:"defaultReasoningEffort"`
	SupportedReasoningEfforts []codexReasoningEffortOpt `json:"supportedReasoningEfforts"`
}

type codexReasoningEffortOpt struct {
	ReasoningEffort string `json:"reasoningEffort"`
	Description     string `json:"description"`
}

type codexAppServerRateLimitsResult struct {
	RateLimits          *codexAppServerRateLimitBucket            `json:"rateLimits"`
	RateLimitsByLimitID map[string]*codexAppServerRateLimitBucket `json:"rateLimitsByLimitId"`
}

type codexAppServerRateLimitBucket struct {
	LimitID   string                      `json:"limitId"`
	LimitName string                      `json:"limitName"`
	PlanType  string                      `json:"planType"`
	Primary   *codexAppServerWindow       `json:"primary"`
	Secondary *codexAppServerWindow       `json:"secondary"`
}

type codexAppServerWindow struct {
	UsedPercent        *float64        `json:"usedPercent"`
	UsedPercentSnake   *float64        `json:"used_percent"`
	WindowDurationMins int             `json:"windowDurationMins"`
	WindowMinutesSnake int             `json:"window_minutes"`
	ResetsAt           json.RawMessage `json:"resetsAt"`
	ResetsAtSnake      json.RawMessage `json:"resets_at"`
}

func (w *codexAppServerWindow) usedPct() (float64, bool) {
	if w == nil {
		return 0, false
	}
	if w.UsedPercent != nil {
		return *w.UsedPercent, true
	}
	if w.UsedPercentSnake != nil {
		return *w.UsedPercentSnake, true
	}
	return 0, false
}

func (w *codexAppServerWindow) windowMins() int {
	if w == nil {
		return 0
	}
	if w.WindowDurationMins > 0 {
		return w.WindowDurationMins
	}
	return w.WindowMinutesSnake
}

func (w *codexAppServerWindow) resetTime() *time.Time {
	if w == nil {
		return nil
	}
	raw := w.ResetsAt
	if len(bytesTrimSpace(raw)) == 0 {
		raw = w.ResetsAtSnake
	}
	return parseCodexResetRaw(raw)
}

func parseCodexAppServerRateLimits(raw json.RawMessage, fetchedAt time.Time) (PoolSnapshot, error) {
	var resp codexAppServerRateLimitsResult
	if err := json.Unmarshal(raw, &resp); err != nil {
		return PoolSnapshot{}, fmt.Errorf("parse codex account/rateLimits/read response: %w", err)
	}

	bucket := resp.RateLimits
	if bucket == nil || (bucket.Primary == nil && bucket.Secondary == nil) {
		if b, ok := resp.RateLimitsByLimitID["codex"]; ok && b != nil {
			bucket = b
		}
	}
	if bucket == nil {
		return PoolSnapshot{}, errors.New("codex account/rateLimits/read returned no rateLimits payload")
	}

	snap := PoolSnapshot{
		HarnessID: CodexHarnessID,
		PoolID:    CodexPoolID,
		PoolLabel: CodexPoolLabel,
		FetchedAt: fetchedAt.UTC(),
		Source:    CodexSourceAppServer,
		Stale:     false,
	}

	hasData := false
	applyWindow := func(w *codexAppServerWindow, defaultWeekly bool) {
		if w == nil {
			return
		}
		pct, ok := w.usedPct()
		if !ok {
			return
		}
		hasData = true
		resetAt := w.resetTime()

		isWeekly := defaultWeekly
		if mins := w.windowMins(); mins > 0 {
			isWeekly = mins >= 24*60
		}
		if isWeekly {
			snap.WeeklyUsedPct = clampPct(pct)
			snap.WeeklyResetAt = resetAt
		} else {
			snap.Burst5hPct = clampPct(pct)
			snap.Burst5hResetAt = resetAt
		}
	}

	applyWindow(bucket.Primary, false)
	applyWindow(bucket.Secondary, true)

	if !hasData {
		return PoolSnapshot{}, errors.New("codex account/rateLimits/read returned no primary or secondary windows")
	}
	return snap, nil
}

func applyCodexWindowRollover(snap PoolSnapshot, now time.Time) PoolSnapshot {
	if snap.WeeklyResetAt != nil {
		t := snap.WeeklyResetAt.UTC()
		if now.After(t) {
			snap.WeeklyUsedPct = 0
			snap.WeeklyResetAt = nil
		} else {
			snap.WeeklyResetAt = &t
		}
	}
	if snap.Burst5hResetAt != nil {
		t := snap.Burst5hResetAt.UTC()
		if now.After(t) {
			snap.Burst5hPct = 0
			snap.Burst5hResetAt = nil
		} else {
			snap.Burst5hResetAt = &t
		}
	}
	return snap
}

func rolloverCodexSnapshots(snaps []PoolSnapshot, now time.Time) []PoolSnapshot {
	out := make([]PoolSnapshot, len(snaps))
	for i, s := range snaps {
		out[i] = applyCodexWindowRollover(s, now)
	}
	return out
}

// =========================================================================
// ~/.codex/sessions/**/*.jsonl fallback parser
// =========================================================================

type codexSessionFile struct {
	path    string
	modTime time.Time
}

type codexRateLimitEntry struct {
	fetchedAt      time.Time
	weeklyUsedPct  float64
	weeklyResetAt  *time.Time
	burst5hPct     float64
	burst5hResetAt *time.Time
}

func (c *CodexAdapter) listRecentSessionFiles() ([]codexSessionFile, error) {
	if strings.TrimSpace(c.SessionsDir) == "" {
		return nil, nil
	}
	if _, err := os.Stat(c.SessionsDir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	var files []codexSessionFile
	err := filepath.WalkDir(c.SessionsDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			// Skip unreadable subdirectories/files gracefully.
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		files = append(files, codexSessionFile{
			path:    path,
			modTime: info.ModTime().UTC(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(files, func(i, j int) bool {
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.After(files[j].modTime)
		}
		return files[i].path > files[j].path
	})

	if len(files) > maxCodexSessionFiles {
		files = files[:maxCodexSessionFiles]
	}
	return files, nil
}

func (c *CodexAdapter) readLatestSessionRateLimits() (codexRateLimitEntry, string, bool, error) {
	files, err := c.listRecentSessionFiles()
	if err != nil {
		return codexRateLimitEntry{}, "", false, err
	}
	if len(files) == 0 {
		return codexRateLimitEntry{}, "", false, nil
	}

	var (
		best          codexRateLimitEntry
		found         bool
		observedModel string
	)

	for _, f := range files {
		entry, model, ok := parseCodexSessionFile(f.path, f.modTime)
		if observedModel == "" && model != "" {
			observedModel = model
		}
		if !ok {
			continue
		}
		if !found || entry.fetchedAt.After(best.fetchedAt) {
			best = entry
			found = true
			if model != "" {
				observedModel = model
			}
		}
	}

	return best, observedModel, found, nil
}

func (c *CodexAdapter) scanObservedSessionModels() []string {
	files, err := c.listRecentSessionFiles()
	if err != nil || len(files) == 0 {
		return nil
	}

	seen := make(map[string]bool)
	var models []string
	for _, f := range files {
		for _, m := range scanModelsInCodexFile(f.path) {
			if !seen[m] {
				seen[m] = true
				models = append(models, m)
			}
		}
	}
	return models
}

type codexJSONLLine struct {
	Timestamp  string           `json:"timestamp"`
	Type       string           `json:"type"`
	Model      string           `json:"model"`
	RateLimits *codexRateLimits `json:"rate_limits"`
	Payload    *struct {
		Type       string           `json:"type"`
		Model      string           `json:"model"`
		RateLimits *codexRateLimits `json:"rate_limits"`
	} `json:"payload"`
}

type codexRateLimits struct {
	Primary   *codexRateWindow `json:"primary"`
	Secondary *codexRateWindow `json:"secondary"`
	FiveHour  *codexRateWindow `json:"five_hour"`
	SevenDay  *codexRateWindow `json:"seven_day"`
}

type codexRateWindow struct {
	UsedPercent     *float64        `json:"used_percent"`
	UsedPercentage  *float64        `json:"used_percentage"`
	WindowMinutes   int             `json:"window_minutes"`
	ResetsAt        json.RawMessage `json:"resets_at"`
	ResetsInSeconds *float64        `json:"resets_in_seconds"`
}

func (w *codexRateWindow) usedPct() (float64, bool) {
	if w == nil {
		return 0, false
	}
	if w.UsedPercent != nil {
		return *w.UsedPercent, true
	}
	if w.UsedPercentage != nil {
		return *w.UsedPercentage, true
	}
	return 0, false
}

func parseCodexResetRaw(rawMsg json.RawMessage) *time.Time {
	if len(rawMsg) == 0 {
		return nil
	}
	raw := strings.TrimSpace(string(rawMsg))
	if raw == "" || raw == "null" {
		return nil
	}
	// RFC3339 string?
	if strings.HasPrefix(raw, `"`) {
		var s string
		if json.Unmarshal(rawMsg, &s) == nil {
			if parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s)); err == nil {
				t := parsed.UTC()
				return &t
			}
		}
		return nil
	}
	// Unix epoch seconds (int or float).
	if sec, err := strconv.ParseFloat(raw, 64); err == nil && sec > 0 {
		t := time.Unix(int64(sec), 0).UTC()
		return &t
	}
	return nil
}

func (w *codexRateWindow) resetTime(entryTime time.Time) *time.Time {
	if w == nil {
		return nil
	}
	if t := parseCodexResetRaw(w.ResetsAt); t != nil {
		return t
	}
	if w.ResetsInSeconds != nil && *w.ResetsInSeconds > 0 && !entryTime.IsZero() {
		t := entryTime.Add(time.Duration(*w.ResetsInSeconds * float64(time.Second))).UTC()
		return &t
	}
	return nil
}

func parseCodexSessionFile(path string, fallbackTime time.Time) (codexRateLimitEntry, string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return codexRateLimitEntry{}, "", false
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), maxCodexLineBytes)

	var (
		best          codexRateLimitEntry
		found         bool
		observedModel string
	)

	for scanner.Scan() {
		lineBytes := bytesTrimSpace(scanner.Bytes())
		if len(lineBytes) == 0 || lineBytes[0] != '{' {
			continue
		}

		var line codexJSONLLine
		if err := json.Unmarshal(lineBytes, &line); err != nil {
			continue
		}

		if m := extractCodexLineModel(line); m != "" {
			observedModel = m
		}

		rl := line.RateLimits
		if rl == nil && line.Payload != nil {
			rl = line.Payload.RateLimits
		}
		if rl == nil {
			continue
		}

		entryTime := fallbackTime.UTC()
		if ts := strings.TrimSpace(line.Timestamp); ts != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, ts); err == nil {
				entryTime = parsed.UTC()
			}
		}

		entry, ok := parseCodexRateLimits(rl, entryTime)
		if !ok {
			continue
		}
		if !found || !entry.fetchedAt.Before(best.fetchedAt) {
			best = entry
			found = true
		}
	}

	return best, observedModel, found
}

func parseCodexRateLimits(rl *codexRateLimits, entryTime time.Time) (codexRateLimitEntry, bool) {
	if rl == nil {
		return codexRateLimitEntry{}, false
	}

	entry := codexRateLimitEntry{
		fetchedAt: entryTime.UTC(),
	}
	hasData := false

	applyWindow := func(w *codexRateWindow, defaultWeekly bool) {
		if w == nil {
			return
		}
		pct, ok := w.usedPct()
		if !ok {
			return
		}
		hasData = true
		resetAt := w.resetTime(entryTime)

		isWeekly := defaultWeekly
		if w.WindowMinutes > 0 {
			isWeekly = w.WindowMinutes >= 24*60
		}
		if isWeekly {
			entry.weeklyUsedPct = clampPct(pct)
			entry.weeklyResetAt = resetAt
		} else {
			entry.burst5hPct = clampPct(pct)
			entry.burst5hResetAt = resetAt
		}
	}

	// Codex CLI uses primary (5h / 300m) and secondary (7d / 10080m).
	applyWindow(rl.Primary, false)
	applyWindow(rl.Secondary, true)
	// Also support explicit five_hour / seven_day keys if present.
	applyWindow(rl.FiveHour, false)
	applyWindow(rl.SevenDay, true)

	return entry, hasData
}

func scanModelsInCodexFile(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), maxCodexLineBytes)

	seen := map[string]bool{}
	var out []string
	for scanner.Scan() {
		lineBytes := bytesTrimSpace(scanner.Bytes())
		if len(lineBytes) == 0 || lineBytes[0] != '{' {
			continue
		}
		var line codexJSONLLine
		if err := json.Unmarshal(lineBytes, &line); err != nil {
			continue
		}
		if m := extractCodexLineModel(line); m != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

func extractCodexLineModel(line codexJSONLLine) string {
	if line.Payload != nil {
		if m := strings.TrimSpace(line.Payload.Model); m != "" {
			return m
		}
	}
	return strings.TrimSpace(line.Model)
}

func bytesTrimSpace(b []byte) []byte {
	start := 0
	for start < len(b) && (b[start] == ' ' || b[start] == '\t' || b[start] == '\r' || b[start] == '\n') {
		start++
	}
	end := len(b)
	for end > start && (b[end-1] == ' ' || b[end-1] == '\t' || b[end-1] == '\r' || b[end-1] == '\n') {
		end--
	}
	return b[start:end]
}

func codexModelLabel(id string) string {
	lower := strings.ToLower(id)
	switch {
	case strings.HasPrefix(lower, "gpt-"):
		return "GPT-" + strings.TrimPrefix(id, id[:4])
	default:
		return id
	}
}

func codexEffortsForModel(id string) []string {
	lower := strings.ToLower(id)
	if strings.Contains(lower, "5.3") || strings.Contains(lower, "5.2") || strings.Contains(lower, "pro") {
		return []string{"low", "medium", "high", "xhigh"}
	}
	return []string{"low", "medium", "high"}
}
