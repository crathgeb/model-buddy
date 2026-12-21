# model-buddy — Engineering Specification (`docs/spec.md`)

> **Status:** Authoritative engineering specification — **Milestones M1–M4 implemented and shipped**.  
> **Companion Specs:** [docs/model-buddy-plan.md](model-buddy-plan.md) (product overview & completed milestones), [DESIGN.md](../DESIGN.md) (Quiet Utility visual design system — Stone Light & Soft Graphite Dark), [internal/ui/assets/](../internal/ui/assets/) (shipped embedded Web UI; [mockups/model-buddy-ui-mock.html](../mockups/model-buddy-ui-mock.html) is the historical M0 prototype).  
> **Runtime Target:** Single-binary Go `1.25+` (`darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`), zero external runtime dependencies for Core CLI, Fast Rules classifier, and embedded Web UI (`embed.FS`).

---

## 1. Architecture & Dependency Policy

### 1.1 Package Layout

```text
~/dev/crathgeb/model-buddy/
├── cmd/model-buddy/           # CLI entrypoint, command router, flag parsing
├── internal/
│   ├── config/                # YAML schema, defaults, validation, atomic save
│   ├── store/                 # State paths, atomic JSON IO, flock-based inflight TTL & audit.jsonl stores
│   ├── harness/               # HarnessAdapter interface, registry, antigravity, claude_code, codex, custom
│   ├── quota/                 # Option C pacing evaluator, PoolState calculation, stale-data policy
│   ├── classifier/            # Classifier interface: fast_rules, system_one, harness_llm
│   ├── sysone/                # System One 3-model registry (kev, openjev, jev-api), real installers, PID daemons, health checks
│   ├── engine/                # Core Pick() & Simulate() pipeline: Classify -> Filter/Validate -> Walk Fallbacks -> Pace -> Reserve -> Explain
│   └── ui/                    # Localhost net/http API + embed.FS Quiet Utility web UI (internal/ui/assets/)
├── plugin/                    # CLI-only installable agent plugin & model-buddy skill
├── docs/
│   ├── model-buddy-plan.md    # High-level product plan & milestones
│   └── spec.md                # This engineering specification
├── mockups/
│   └── model-buddy-ui-mock.html
├── DESIGN.md
├── AGENTS.md
└── go.mod
```

### 1.2 Dependency Policy

Keep the dependency graph minimal to preserve fast compile times, small binary size, and sub-5ms CLI cold starts:
- **HTTP server & routing:** Go stdlib `net/http` (`http.ServeMux` method+path patterns) + `embed.FS`. Do **not** introduce heavy API codegen frameworks (e.g., Goa) for the private localhost UI endpoints.
- **YAML:** `gopkg.in/yaml.v3`.
- **File locking:** `golang.org/x/sys/unix` (`Flock`) on Unix/macOS (with build-tagged fallback for non-Unix targets).
- **CLI parsing:** Go stdlib `flag` (per-subcommand `flag.NewFlagSet`) — no heavy CLI framework required.
- *(Only two direct module dependencies in `go.mod`: `gopkg.in/yaml.v3` and `golang.org/x/sys`. The optional MCP server was removed/deferred in favor of the CLI-first agent skill workflow.)*

---

## 2. Filesystem Paths & Concurrency

All paths respect XDG overrides (`XDG_CONFIG_HOME`, `XDG_STATE_HOME`) and fall back to standard home paths:

| Purpose | Default Path | Permissions |
|---|---|---|
| User configuration | `~/.config/model-buddy/config.yaml` | Dir `0700`, File `0600` |
| Cached quota snapshots | `~/.local/state/model-buddy/usage/<harness>.json` | Dir `0700`, File `0600` |
| Cached model catalogs | `~/.local/state/model-buddy/models/<harness>.json` | Dir `0700`, File `0600` |
| In-flight reservations | `~/.local/state/model-buddy/inflight.json` | Dir `0700`, File `0600` |
| In-flight lockfile | `~/.local/state/model-buddy/inflight.lock` | File `0600` |
| Request audit log | `~/.local/state/model-buddy/audit.jsonl` | Dir `0700`, File `0600` |
| Audit log lockfile | `~/.local/state/model-buddy/audit.lock` | File `0600` |
| SWR refresh lockfiles | `~/.local/state/model-buddy/refresh-<harness>.lock` | File `0600` |
| System One assets (M3) | `~/.local/state/model-buddy/system-one/<model-id>/` | Dir `0700` |
| Claude statusline shim | `~/.local/state/model-buddy/shims/claude-statusline.sh` | File `0755` |

### 2.1 Atomic File Writes

Every write to `config.yaml`, usage caches, model caches, `inflight.json`, and `audit.jsonl` trims/clears **must** use atomic temp-file-in-same-directory + `fsync` + `os.Rename` so concurrent `model-buddy pick` calls never observe partial JSON or truncated YAML.

### 2.2 Request Audit Log (`audit.jsonl`)

Every real `engine.Pick()` invocation (including eligible-fallback failures like `no_eligible_fallback`) appends a single-line JSON `AuditEntry` to `~/.local/state/model-buddy/audit.jsonl` under exclusive `flock` on `audit.lock`:
- **Bounded retention:** Capped at `DefaultMaxAuditEntries = 1000` entries; oldest entries are trimmed atomically (temp-file + `fsync` + `os.Rename`) when exceeding the cap.
- **Prompt cap:** Prompts are capped at `2000` UTF-8 runes (`prompt_truncated: true` when truncated).
- **Captured fields:** `id` (`aud_<hex>`), `timestamp` (UTC RFC3339), `duration_ms`, request inputs (`prompt`, `prompt_truncated`, `explicit_lane`, `explicit_tags`, `harness_filter`, `exclude_filter`, `critical`, `reserve`, `fresh`), decision context (`quota_policy`, `lane`, `lane_name`, `classifier`, `classifier_fallback_reason`, `matched_tags`), outcome (`harness`, `model`, `effort`, `quota_pool`, `forced_fallback`, `reserved`, `reservation_id`, `cli_flags`, `command`, `reason`, `skipped`, `warnings`, `error`), and optional decision-time `pool_snapshot` (`pool_id`, `pool_label`, `weekly_used_pct`, `effective_weekly_pct`, `burst_5h_pct`, `effective_burst_5h_pct`, `days_left`, `pace`, `level`, `label`, `inflight_count`, `source`, `stale`).
- **Resilience & isolation:** Audit write failures **fail open** (never breaking `engine.Pick()`); missing files return an empty list and corrupt JSONL lines are skipped gracefully on read. `engine.Simulate()` (Step 5 *Try It Out*) **never** writes to `audit.jsonl`.

---

## 3. Configuration Schema (`config.yaml`)

### 3.1 Schema Definition

```yaml
schema_version: 1

harnesses:
  claude-code:
    enabled: true
    extra_models: []          # optional manual model IDs appended to discovered catalog
  antigravity:
    enabled: true
    extra_models: []
  # Optional built-in Codex CLI harness (registered by default; add to enable):
  # codex:
  #   enabled: true
  #   extra_models: []
  # Optional user-defined custom shell harness (type: "custom"):
  # my-cli:
  #   enabled: true
  #   type: custom            # "" (built-in) | "custom"
  #   display_name: My CLI    # defaults to harness ID
  #   binary: my-cli          # executable name for PickResult.Command (defaults to harness ID)
  #   discover_cmd: "my-cli models --json"
  #   usage_cmd: "my-cli usage --json"
  #   timeout_ms: 10000       # per-command timeout in ms (default 10000)
  #   model_flag: "--model"   # CLI flag for model selection (default "--model")
  #   effort_flag: "--effort" # CLI flag for effort selection (default "--effort")
  #   default_pool: "my-cli-main"  # fallback pool ID (defaults to "<id>-main")
  #   source_label: "my-cli usage --json"
  #   extra_models: []

quota_policy: smart           # enum: spread | smart | quality

classifier:
  mode: deterministic         # enum: deterministic | system_one | llm
  system_one:
    active_model: ""          # enum: "" | "kev" | "openjev" | "jev-api"
    endpoint: ""              # e.g. "http://127.0.0.1:8009/v1/systemone" or "https://api.typesafe.ai/v1/systemone"
    api_key_env: "TYPESAFE_API_KEY"
    timeout_ms: 6000
  llm:
    harness: ""               # harness ID for fast LLM classification; chosen by the user
    model: ""                 # until a model is chosen, mode "llm" degrades to Fast Rules with a warning
    effort: ""
    timeout_ms: 4000

default_lane: everyday        # fallback lane ID when prompt matches zero tags

lanes:
  - id: hard
    name: Hard / Deep Work
    description: "Deep reasoning required: designing systems or data models, planning migrations or rollouts, security audits, diagnosing unexplained, intermittent or concurrency bugs, performance problems, production incidents." # optional; used by system_one / llm classifiers
    default: true
    reserve_ttl: 15m          # optional per-lane reservation TTL (default: hard=15m, everyday=8m, quick=2m, custom=10m)
    tags: [architecture, debug, "race condition", planning, security, root-cause, deadlock, concurrency, "system design", migration, performance, profiling, "memory leak", distributed, rfc, "breaking change", incident]
    fallbacks: []             # no models chosen yet; see §3.3

  - id: everyday
    name: Everyday Coding
    description: "Writing or changing code with a clear scope: implement or add a feature, endpoint, caching or retry logic, write tests, refactor, review code, fix an ordinary bug."
    default: true
    reserve_ttl: 8m
    tags: [feature, tests, refactor, "code review", bugfix, "bug fix", api, implement, endpoint, component, "unit test", "integration test", schema, cli, middleware, cleanup]
    fallbacks: []             # no models chosen yet; see §3.3

  - id: quick
    name: Quick & Light
    description: "Trivial, low-effort requests: say or return a greeting such as hello world, ping, spawn an agent for a simple reply, answer a simple question, find where something is, list or summarize files, run a command, fix a typo, rename, bump a version or add a comment."
    default: true
    reserve_ttl: 2m
    tags: [search, summarize, docs, rename, quick, "small edit", typo, comment, readme, format, explain, lookup, changelog, docstring, tldr, grep]
    fallbacks: []             # no models chosen yet; see §3.3
```

### 3.2 Validation & Defaults

- If `config.yaml` does not exist on read, `config.Load()` returns `config.Default()` (matching the defaults above, which name no models) without failing; `config.Save()` creates parent directories and writes atomically.
- `schema_version`: must be `1` (missing defaults to `1`).
- `harnesses`:
  - Built-in harnesses (`claude-code`, `antigravity`, `codex`) use `type: ""` (omitted). `config.Default()` enables `claude-code` and `antigravity`; `codex` is registered in `DefaultRegistry` and can be enabled by adding `codex: { enabled: true }` in `config.yaml` (or toggling it in the Web UI).
  - User-defined shell adapters set `type: "custom"` and may configure `display_name`, `binary`, `discover_cmd`, `usage_cmd`, `timeout_ms` (`>= 0`; `0` uses `10000ms`), `model_flag` (default `"--model"`), `effort_flag` (default `"--effort"`), `default_pool` (default `"<id>-main"`), `source_label`, and `extra_models`. Any `type` other than `""` or `"custom"` fails validation.
- `quota_policy`: must be one of `spread`, `smart`, `quality`.
- `classifier.mode`: must be one of `deterministic`, `system_one`, `llm`.
  - `classifier.system_one.timeout_ms`: defaults to `6000` when `<= 0`.
  - `classifier.system_one.api_key_env`: defaults to `"TYPESAFE_API_KEY"` when empty.
  - `classifier.llm.timeout_ms`: defaults to `4000` when `<= 0`.
- `lanes`:
  - At least 1 lane required.
  - Lane `id`: non-empty, unique, lowercase kebab-case matching `^[a-z0-9][a-z0-9-]{0,63}$`.
  - Lane `name`: non-empty trimmed string.
  - Lane `description`: optional string (trimmed) telling the `system_one` and `llm` classifiers what complexity of task belongs in the lane. When omitted, the built-in lane IDs `hard`, `everyday` and `quick` use the defaults shown in §3.1 (applied at classification time, not written back to the file); custom lanes have none. Editable in the Web UI's Routing Lanes detail pane and persisted via `PUT /api/config`.
  - Lane `reserve_ttl`: optional positive Go duration string (e.g. `"15m"`, `"8m"`, `"2m"`). When omitted, defaults by built-in lane ID (`hard`: `15m`, `everyday`: `8m`, `quick`: `2m`) and `10m` for all custom lanes.
  - Lane `tags`: trimmed, lowercased, deduplicated; empty tags stripped.
  - Lane `fallbacks`: may be empty, which means no models have been chosen yet (§3.3); each entry requires non-empty `harness` and `model`; `effort` may be `""` for models without an effort setting, or to use the harness's default.
- `default_lane`: must reference an existing lane ID; if unset or orphaned, defaults to `everyday` if present, otherwise `lanes[0].id`.

### 3.3 No Hardcoded Models & Starting Lanes

**Rule: model-buddy never ships model names or effort levels.** Models change regularly. Every model that is shown, defaulted to or routed to comes from live discovery, observed usage, or the user's own config. This includes harness aliases. Effort levels guessed from a model's name, and rankings hidden in name matching, count as hardcoding. `internal/guard` fails the build when a model name, or a literal model or effort list, appears in shipped source. Model names in this document's examples are illustrations only.

The System One classifier registry (§6) is separate: its entries are installable classifier integrations, not models that tasks are routed to.

**Starting lanes.** A lane with empty `fallbacks` is filled when it is used (`engine.FillStarterLanes`):
- One fallback per enabled harness, in registry order, using the model that harness marks as its own default (`ModelSpec.default`). If a complete catalog marks none, the first model the harness lists is used. An observed-only list contributes only a marked default.
- All lanes get the same model per harness. They differ only in effort (`hard`: `high`, `quick`: `low`, others: `medium`), and only when the model advertises that level; otherwise `effort` is `""`.
- `pick`, `status` and viewing the UI never write these to `config.yaml`. The UI lists them in `starter_lanes` and shows a notice; saving stores what is shown. `pick` adds a warning.
- If no model is available, the lane stays empty: `pick` returns `no_eligible_fallback` (exit `3`) and the UI shows an empty state.
- Lanes with saved fallbacks are never changed, even when a saved model is missing from the catalog (§4.6).

---

## 4. Harness Adapters (`internal/harness`)

### 4.1 Core Interface & Types

```go
type ModelSpec struct {
    ID          string            `json:"id"`                     // Grouped base ID or alias, as reported by the harness
    Label       string            `json:"label"`                  // Display label reported by the harness (falls back to ID)
    PoolID      string            `json:"pool_id"`                // e.g. "claude-main", "agy-gemini", "agy-claude"
    Efforts     []string          `json:"efforts"`                // Advertised effort levels; empty = no effort setting, unless EffortsUnknown
    RawModelIDs map[string]string `json:"raw_model_ids,omitempty"`// Optional effort -> raw CLI model ID map (e.g. "high" -> "gemini-4-neon-high")
    EffortsUnknown bool           `json:"efforts_unknown,omitempty"` // Effort levels were not reported; never guess them
    Default     bool              `json:"default,omitempty"`      // The harness's own default model
}

type PoolMeta struct {
    ID    string `json:"id"`
    Label string `json:"label"`
}

type PoolSnapshot struct {
    HarnessID     string     `json:"harness_id"`
    PoolID        string     `json:"pool_id"`
    PoolLabel     string     `json:"pool_label"`
    WeeklyUsedPct float64    `json:"weekly_used_pct"`         // 0..100
    WeeklyResetAt *time.Time `json:"weekly_reset_at,omitempty"`
    Burst5hPct    float64    `json:"burst_5h_pct"`            // 0..100
    Burst5hResetAt *time.Time `json:"burst_5h_reset_at,omitempty"`
    FetchedAt     time.Time  `json:"fetched_at"`
    Source        string     `json:"source"`                  // e.g. "agy-usage-json", "claude-statusline", "claude-jsonl-fallback", "none"
    Stale         bool       `json:"stale"`
}

type HarnessAdapter interface {
    ID() string
    DisplayName() string
    Binary() string // CLI executable name used to construct PickResult.Command (e.g. "agy", "claude")
    SourceLabel() string
    DiscoveryCmd() string
    DiscoverModels(ctx context.Context) ([]ModelSpec, []PoolMeta, error)
    FetchQuota(ctx context.Context) ([]PoolSnapshot, error)
    FormatCLIArgs(model string, effort string, catalog []ModelSpec) []string
}
```

### 4.2 Antigravity Adapter (`antigravity`)

Grounded in live `agy` CLI output (`agy models`, `agy usage --json`, `agy --help`):

1. **Model Discovery (`agy models`, timeout `10s`):**
   - `agy models` writes carriage-return (`\r`) spinner frames before printing two-column lines:
     ```text
     gemini-4-neon-high            Gemini Neon (High)
     gemini-4-neon-xhigh           Gemini Neon (XHigh)
     gemini-pro-orchestrator-neon  Orchestrator (Neon)
     claude-opus-5-5-low           Claude Opus 5.5 (Low)
     ```
   - Parser rules:
     - Split stdout by `\n`; for each line take the segment after the last `\r`, strip ANSI escape sequences, trim whitespace, and skip empty or spinner lines (`Fetching available models...`).
     - Split into `rawID` (first whitespace-delimited token) and `rawLabel` (remainder trimmed).
     - Recognize effort suffixes on `rawID`: `-low`, `-medium`, `-high`, `-xhigh`, `-max` when `rawLabel` ends with matching `(Low)`, `(Medium)`, `(High)`, `(XHigh)`, `(Max)`.
     - Group effort-suffixed entries under their base `ID` (e.g., `gemini-4-neon` with label `Gemini Neon`, `Efforts` sorted in canonical order `["low", "medium", "high", "xhigh", "max"]`, and `RawModelIDs[effort] = rawID`).
     - Models without a recognized effort suffix (e.g., `gemini-pro-orchestrator-neon` → `Orchestrator (Neon)`) remain distinct entries with `Efforts: []`.
   - Cache discovered models in `~/.local/state/model-buddy/models/antigravity.json` (see §4.6).

2. **Quota Fetch (`agy usage --json`, timeout `10s`):**
   - Actual JSON structure:
     ```json
     {
       "status": "SUCCESS",
       "command": {
         "name": "usage",
         "data": {
           "groups": [
             {
               "name": "Gemini Models",
               "description": "Models within this group: Gemini Neon, Gemini Carbon, ...",
               "buckets": [
                 { "id": "gemini-weekly", "window": "weekly", "remaining_fraction": 0.4242, "reset_time": "2026-12-19T18:10:01Z" },
                 { "id": "gemini-5h",     "window": "5h",     "remaining_fraction": 0.9415, "reset_time": "2026-12-19T05:44:46Z" }
               ]
             },
             {
               "name": "Claude and GPT models",
               "description": "Models within this group: Claude Opus 5.5, Claude Sonnet 5.5",
               "buckets": [
                 { "id": "3p-weekly", "window": "weekly", "remaining_fraction": 1 },
                 { "id": "3p-5h",     "window": "5h",     "remaining_fraction": 1 }
               ]
             }
           ]
         }
       }
     }
     ```
   - Mapping rules:
     - Derive canonical `PoolID` from group/bucket prefix: `gemini-*` → `agy-gemini` (`Gemini Models Pool`), `3p-*` → `agy-claude` (`3rd-Party (Claude) Pool`), any future group → `agy-<slug(group.name)>`.
     - Convert remaining fraction to used percentage: `used_pct = clamp((1.0 - remaining_fraction) * 100.0, 0, 100)`.
     - Parse `reset_time` as RFC3339 when present and non-empty. When `remaining_fraction == 1.0` and `reset_time` is omitted, leave `WeeklyResetAt` / `Burst5hResetAt` `nil` (treated by the pacing engine as `0% used`, full `7.0d` headroom).
     - Dynamically assign each discovered model's `PoolID` by matching its display label against `groups[].description` (case-insensitive substring match), falling back to prefix rules (`claude-*` / `gpt-*` → `agy-claude`, all others → `agy-gemini`).
   - **Stale-While-Revalidate (SWR) usage cache (`~/.local/state/model-buddy/usage/antigravity.json`):**
     - Split into `FreshTTL = 60s` and `SWRWindow = 30m`:
       - **`age <= 60s` (fresh):** Serve directly from cache (`Stale: false`); do not shell out to `agy usage --json`.
       - **`60s < age <= 30m` (SWR):** `model-buddy pick` returns immediately (`<5ms`) using the cached snapshot plus active in-flight reservation counts (`Stale: false`), and spawns a detached background process (`model-buddy _refresh --harness antigravity`, new session / closed stdio) to revalidate asynchronously.
       - **`age > 30m` or cache missing (expired):** Acquires a blocking cross-process exclusive `flock` on `~/.local/state/model-buddy/refresh-antigravity.lock`, re-checks cache freshness in `QuotaModeSWR` (returning fresh cached snapshots immediately if another caller or `_refresh` just populated them), and otherwise performs a synchronous `agy usage --json` fetch. If the live fetch fails or times out and a cached snapshot exists, falls back to the cached snapshot with `Stale: true` and a warning (or fails open with `Source: "none"` if no cache exists).
     - **Deduplicated background & synchronous refresh:** Both detached `model-buddy _refresh --harness <id>` (non-blocking `LOCK_EX | LOCK_NB`, exiting `0` immediately if locked) and synchronous cold-cache refreshes in `FetchQuotaWithMode` (blocking `LOCK_EX` + `QuotaModeSWR` cache re-check) coordinate on `~/.local/state/model-buddy/refresh-<harness>.lock` and atomically write `usage/<harness>.json` without deleting active in-flight reservations.
     - **Explicit bypass:** `model-buddy pick --fresh`, `model-buddy status --refresh`, and `POST /api/harnesses/antigravity/refresh` bypass both `FreshTTL` and `SWRWindow` and perform a synchronous refresh.

3. **CLI Flag Formatting (`Binary` & `FormatCLIArgs`):**
   - `Binary()` returns `"agy"`.
   - If `effort != ""` and `catalog` has `RawModelIDs[effort]` for `model`, return `["--model", rawID]` (matches `agy models` directly); otherwise if `effort != ""`, return `["--model", model, "--effort", effort]`; else return `["--model", model]`.
   - Full argv `command` is `append([]string{"agy"}, cliFlags...)` (e.g. `["agy", "--model", "gemini-4-neon-high"]`).

### 4.3 Claude Code Adapter (`claude-code`)

Grounded in live `claude --help`, `~/.claude/settings.json`, and Claude Code `statusLine` JSON stdin:

1. **Model Discovery:**
   - Source: the model catalog Claude Code saves per account at `~/.claude/cache/model-catalog/<organizationUuid>-<first 12 hex of sha256(accountUuid)>-cc.json`. It is internal and undocumented, so it is only read, never written, and every field is optional:
     - `catalog.config.models[]`: `id`, `name` (label), `runtime.effort_levels`. A model is recorded as having no effort setting only when `thinking.type` is `"none"`; otherwise missing levels are unknown.
     - `catalog.config.provider_alias_targets`: alias name → target model ID (a string or `{"default": "<id>"}`). An alias takes its target's effort levels.
     - `fetchedAt` (ms) becomes the catalog's age. `catalog.state.model` is the default model, unless the user set `model` in `~/.claude/settings.json`.
   - Account choice: the signed-in account's identifiers are read from `~/.claude.json` (`oauthAccount`). An exact file name wins, then a single file that names the account or organization. If the account is unknown, a single file is used. Any other case is an error; another account's catalog is never used, including one model-buddy saved before the account changed.
   - Observed models are appended with unknown efforts: `model` and `modelSettings` keys in `~/.claude/settings.json`, and `observed_model_id` in `usage/claude-code.json`. `extra_models` follow.
   - If the catalog is missing, unrecognized or ambiguous, discovery fails and degrades as in §4.6.

2. **Non-Destructive Statusline Cache Shim (`model-buddy setup claude-code`):**
   - Claude Code passes JSON on `stdin` to `statusLine.command` containing:
     ```json
     {
       "model": { "id": "claude-opus-5-5", "display_name": "Claude Opus" },
       "rate_limits": {
         "five_hour": { "used_percentage": 34.0, "resets_at": 1781600400 },
         "seven_day": { "used_percentage": 12.0, "resets_at": 1782108000 }
       }
     }
     ```
   - `model-buddy setup claude-code`:
     1. Reads `~/.claude/settings.json` as generic `map[string]any` (preserving all unrelated keys, hooks, and formatting).
     2. Checks if `statusLine.command` is already our shim (`model-buddy _shim claude-statusline` or `~/.local/state/model-buddy/shims/claude-statusline.sh`): if so, idempotently updates the shim and reports `"already installed"`.
     3. If a different `statusLine.command` already exists, saves the original command string into `~/.local/state/model-buddy/shims/claude-statusline-upstream.txt` and installs our wrapper script at `~/.local/state/model-buddy/shims/claude-statusline.sh` which:
        - Buffers `stdin` once,
        - Invokes `model-buddy _shim claude-statusline` (or lightweight JSON parser) asynchronously/quickly to atomically update `~/.local/state/model-buddy/usage/claude-code.json` whenever `rate_limits` is present, and
        - Pipes the exact original `stdin` to the saved upstream command and prints its exact `stdout` (or prints empty line if there was no prior statusline).
     4. Writes updated `~/.claude/settings.json` atomically (`0600`) after creating a timestamped backup `~/.claude/settings.json.model-buddy.bak` (first install only).
     5. Supports `model-buddy setup claude-code --uninstall` to cleanly restore the original `statusLine` entry.
   - **Installation detection (`IsStatuslineInstalled()`):**
     - Inspects `~/.claude/settings.json` and returns `true` iff `statusLine.command` points to model-buddy's telemetry shim (`~/.local/state/model-buddy/shims/claude-statusline.sh`, a path ending in `shims/claude-statusline.sh`, or containing `model-buddy _shim claude-statusline`).
     - Used by `FetchQuotaWithMode` to emit an actionable warning (`"claude-code telemetry shim installed; run any Claude Code prompt to record live quota"` when installed vs. `"claude-code quota telemetry missing; run 'model-buddy setup claude-code'"` when not installed) and by `GET /api/harnesses` to drive Step 1's one-click setup/uninstall button and live telemetry polling.

3. **Quota Fetch (`FetchQuota`):**
   - Primary source: read `~/.local/state/model-buddy/usage/claude-code.json`.
   - Convert Unix epoch `resets_at` (seconds) to `*time.Time` UTC.
   - If `resets_at` is in the past (window has already rolled over since the last Claude Code turn), treat that window's `used_pct` as `0.0` and `ResetAt = nil` (do not falsely block a fresh window!).
   - Freshness: mark `Stale = true` if `time.Since(FetchedAt) > 6*time.Hour` (or if the file does not exist yet: `Source: "none"`, `Stale: true`, `WeeklyUsedPct: 0`, `Burst5hPct: 0`).

4. **CLI Flag Formatting (`Binary` & `FormatCLIArgs`):**
   - `Binary()` returns `"claude"`.
   - If `effort != ""`, return `["--model", model, "--effort", effort]`; else return `["--model", model]`.
   - Full argv `command` is `append([]string{"claude"}, cliFlags...)` (e.g. `["claude", "--model", "opus", "--effort", "high"]`).

### 4.4 Codex CLI Adapter (`codex`)

Grounded in live `codex app-server --stdio` JSON-RPC 2.0 queries (zero tokens, no session files written), with SWR caching and graceful fallback to local `~/.codex/sessions/` JSONL telemetry:

1. **Identity & Metadata:**
   - `ID()`: `"codex"`, `DisplayName()`: `"Codex CLI"`, `Binary()`: `"codex"`, `SourceLabel()`: `"codex app-server (JSONL fallback)"`, `DiscoveryCmd()`: `"codex app-server --stdio"`.
   - Single pool: `codex-main` (`Codex CLI Pool`).

2. **Live JSON-RPC 2.0 Handshake (`codex app-server --stdio`):**
   - Spawns `codex app-server --stdio` with a default `10s` context timeout (`CodexCmdTimeout`), sends newline-delimited JSON-RPC 2.0 `initialize` (`clientInfo: { name: "model-buddy", version: ... }`), waits for its response, sends the `initialized` notification, runs the requested RPC(s), and cleanly closes `stdin` so the subprocess exits (terminating cleanly on timeout or error with zero leaked processes).

3. **Model Discovery (`DiscoverModels`):**
   - Queries `model/list` (paginating through `result.nextCursor` when present), skips `hidden: true` models, preserves advertised `supportedReasoningEfforts` order, maps each model to `pool_id: "codex-main"`, marks the `isDefault` model, persists `~/.local/state/model-buddy/models/codex.json`, and appends configured `config.harnesses["codex"].extra_models` (deduplicated). A model that reports no `supportedReasoningEfforts` has unknown efforts.
   - If live `codex app-server` discovery fails (binary missing, offline, unauthenticated, timeout), it degrades as in §4.6. Observed models are those seen in `~/.codex/sessions/**/*.jsonl`.

4. **Quota Fetch, SWR Caching & Fallback Chain (`FetchQuota` & `FetchQuotaWithMode`):**
   - `FetchQuota(ctx)` queries `account/rateLimits/read` (`params: null`), reads `result.rateLimits` (or `result.rateLimitsByLimitId["codex"]`), maps `primary`/`secondary` by `windowDurationMins` (`< 1440` → `Burst5hPct`/`Burst5hResetAt`, `>= 1440` → `WeeklyUsedPct`/`WeeklyResetAt`), rolls over expired reset timestamps to `0%`, sets `Source: "codex-app-server"`, and atomically writes `~/.local/state/model-buddy/usage/codex.json` without deleting active in-flight reservations.
   - `FetchQuotaWithMode(ctx, mode)` mirrors `AntigravityAdapter`'s SWR cache and cross-process `flock` (`refresh-codex.lock`):
     - `age <= 60s` (`CodexFreshTTL`): serves cached snapshots immediately (with expired-window rollover) without spawning `codex`.
     - `60s < age <= 30m` (`CodexSWRWindow`): serves cached snapshots immediately (with expired-window rollover) and spawns detached `model-buddy _refresh --harness codex`.
     - `age > 30m`, missing cache, or `QuotaModeFresh`: acquires blocking `flock` on `refresh-codex.lock`, re-checks cache freshness in `QuotaModeSWR`, and runs a synchronous live RPC.
     - **Graceful fallback chain on live RPC failure:**
       1. Scans up to the 25 most recent `~/.codex/sessions/**/*.jsonl` files (lines up to `4 MiB`) for the newest `rate_limits` entry (`Source: "codex-jsonl"`, marking `Stale: true` if older than `6h` and applying window rollover) with a non-fatal warning.
       2. Else serves stale `usage/codex.json` (`Stale: true`, with window rollover) with a warning.
       3. Else fails open (`Source: "none"`, `Stale: true`) with an actionable warning (`model-buddy setup codex`).

5. **CLI Flag Formatting (`FormatCLIArgs`):**
   - If `effort != ""` and `catalog` defines `RawModelIDs[effort]`, returns `["--model", rawID]`; otherwise returns `["--model", model, "-c", "model_reasoning_effort=" + effort]`. When `effort == ""`, returns `["--model", model]`.

### 4.5 Custom Shell Harness Adapter (`type: "custom"`)

Registered automatically by `harness.RegistryForConfig()` in sorted ID order for every `config.harnesses.<id>` entry with `type: "custom"`:

1. **Configuration & Defaults:**
   - `DisplayName` defaults to `<id>`, `Binary` defaults to `<id>`, `DefaultPool` defaults to `"<id>-main"`, `ModelFlag` defaults to `"--model"`, `EffortFlag` defaults to `"--effort"`, `TimeoutMS` defaults to `10000` (`10s`), `SourceLabel` defaults to `usage_cmd` (or `"custom shell adapter"`).
   - Commands run via `sh -c <cmd>` with context deadline enforcement.

2. **Model Discovery (`discover_cmd`):**
   - Accepts either a JSON object `{"models": [<ModelSpec>...], "pools": [<PoolMeta>...]}` or a top-level JSON array `[<ModelSpec>...]`.
   - Missing `label` defaults to `id`; missing `pool_id` defaults to `default_pool`; configured `extra_models` are appended (deduplicated). If `pools` is omitted, pools are derived from models (or `default_pool`). Persists catalog to `models/<id>.json`.

3. **Quota Fetch (`usage_cmd` & `FetchQuotaWithMode`):**
   - Accepts `{"pools": [...]}` envelope, a top-level array `[...]`, or a single pool object supporting `pool_id`/`id`, `pool_label`/`label`, `weekly_used_pct`/`used_pct`, `weekly_reset_at`/`reset_at` (RFC3339), `burst_5h_pct`, and `burst_5h_reset_at` (RFC3339). Expired reset timestamps roll over to `0%`.
   - Writes `usage/<id>.json` (`Source: "custom-shell"`) without deleting active in-flight reservations.
   - `FetchQuotaWithMode` serves cached snapshots within `CustomFreshTTL` (`60s`); on timeout, non-zero exit, malformed JSON, or omitted `usage_cmd`, falls back to stale cache if present or fails open with `Source: "none"` and a warning.

4. **CLI Flag Formatting (`FormatCLIArgs`):**
   - Uses `RawModelIDs[effort]` if present (`[model_flag, rawID]`), otherwise `[model_flag, model, effort_flag, effort]` (or `[model_flag, model]` when `effort == ""`).

### 4.6 Cached Catalog & Live-Catalog Model Drift Validation

- `harness.ResolveCatalog` is the only way the CLI, engine and UI obtain models. Adapters' `DiscoverModels` does live discovery only and returns an error on failure.
- Each harness caches its latest discovered `[]ModelSpec` (without `extra_models`) in `~/.local/state/model-buddy/models/<harness>.json`, with a `format_version`. A file without the current version is ignored and rediscovered: v0.3.0 and older could save compiled-in models there. Bump `CatalogFormatVersion` whenever older files must not be trusted.
- A catalog is used for `1h`, then refreshed: `status` and the UI rediscover (within `5s`); `pick` uses the saved one and refreshes it in the background through `_refresh`. Claude Code's catalog is a local file and is read every time. `Simulate()` only reads saved catalogs. The UI server waits `1m` before repeating a failed discovery, unless the user presses Refresh.
- When discovery fails, the result is, in order: the saved catalog marked stale; observed models plus `extra_models`; nothing. Each comes with a warning. A list is never guessed. Catalogs older than 7 days are also marked stale.
- Whenever a **complete** catalog exists (from discovery, live or saved; not an observed-only list), `engine.Pick()` validates each candidate fallback's `model` against:
  1. Any `ModelSpec.ID` in the discovered catalog (or any value in `ModelSpec.RawModelIDs`), **OR**
  2. Any manual ID configured in `config.harnesses[<harness>].extra_models`.
- If the candidate `model` is missing (e.g., deprecated or renamed upstream), `Pick()` skips that candidate, appends a descriptive entry to `skipped[]`, and emits a non-fatal warning in `PickResult.Warnings` (e.g., `"lane \"hard\" fallback #2 references missing antigravity model \"gemini-4-old\" (not in discovered catalog or extra_models)"`).
- Without a complete catalog, validation **fails open**, so a failed discovery never blocks a saved pick.
- `model-buddy status` (and `GET /api/harnesses`) runs the same drift check across all configured lane fallbacks and surfaces any missing/renamed models in `warnings`.

---

## 5. Option C Quota Pacing Engine (`internal/quota` & `internal/store`)

### 5.1 Constants

| Constant | Value | Purpose |
|---|---|---|
| `WeeklyWindow` | `7 * 24h` (`168h`) | Weekly quota window duration |
| `MinElapsedFrac` | `0.08` (`~13.4h`) | Floor to avoid divide-by-zero / early-week pace spikes |
| `PaceHotThreshold` | `1.15` | Ratio (`effective_used / elapsed_frac`) considered ahead of pace |
| `SmartReservePct` | `75.0` | Weekly % above which `smart` reserves remaining headroom when ahead of pace |
| `QualityCapPct` | `90.0` | Weekly % above which `quality` steps down |
| `HardBlockWeeklyPct` | `95.0` | Weekly % hard block across all policies |
| `BurstWarnPct` | `75.0` | 5-hour burst warning threshold |
| `BurstBlockPct` | `90.0` | 5-hour burst hard block across all policies |
| `ExpiringWindow` | `24h` (`1.0d`) | Use-it-or-lose-it window before weekly reset |
| `AgyFreshTTL` / `CodexFreshTTL` | `60s` | Antigravity & Codex usage cache fresh window (served without refresh) |
| `AgySWRWindow` / `CodexSWRWindow` | `30m` | Antigravity & Codex usage cache SWR window (served immediately + detached `_refresh`) |
| `InFlightDefaultTTL` | `10m` | Default reservation TTL for custom lanes / `record` (built-in lane defaults: `hard=15m`, `everyday=8m`, `quick=2m`) |
| `InFlightWeeklyWeightPct` | `1.5` | Estimated weekly % added per active in-flight dispatch |
| `InFlightBurstWeightPct` | `4.0` | Estimated 5h burst % added per active in-flight dispatch |

### 5.2 Pool Evaluation Formula

Given a `PoolSnapshot` `s`, current time `now`, and active in-flight reservation count `n` for `(s.HarnessID, s.PoolID)`:

1. **Effective usage (with in-flight smoothing):**
   - Count **all** reservations for `(s.HarnessID, s.PoolID)` where `expires_at > now`, regardless of `s.FetchedAt`. Reservations intentionally persist until explicitly released (`model-buddy release <id>`) or until TTL expiry—erring on the cautious side while work is in flight so frequent telemetry snapshots (e.g., Claude Code statusLine redraws arriving milliseconds after `pick --reserve`) never prematurely erase active headroom.
   - `effWeekly = clamp(s.WeeklyUsedPct + float64(n)*InFlightWeeklyWeightPct, 0, 100)`
   - `effBurst  = clamp(s.Burst5hPct    + float64(n)*InFlightBurstWeightPct, 0, 100)`
   - Note: if `s.WeeklyResetAt != nil && now.After(*s.WeeklyResetAt)`, reset `s.WeeklyUsedPct = 0` before adding in-flight weight; same for `s.Burst5hResetAt`.

2. **Remaining time & elapsed fraction:**
   - If `s.WeeklyResetAt == nil`: `daysLeft = 7.0`, `elapsedFrac = MinElapsedFrac` (unless `effWeekly == 0`, in which case `pace = 0.0`).
   - Else: `rem = max(0, s.WeeklyResetAt.Sub(now))`, `daysLeft = rem.Hours() / 24.0`, `elapsedFrac = clamp((WeeklyWindow - rem) / WeeklyWindow, MinElapsedFrac, 1.0)`.
   - `pace = (effWeekly / 100.0) / elapsedFrac` (or `0.0` when `effWeekly == 0`).

3. **Pool Level Classification (evaluated top-to-bottom, first match wins):**
   1. `blocked`: `effWeekly >= 95.0 || effBurst >= 90.0`
      - Label: `"5h burst full"` if `effBurst >= 90.0` else `"Almost maxed out"`.
   2. `expiring`: `daysLeft <= 1.0 && pace <= 1.0`
      - Label: `"Resets soon · use freely"`.
      - *(Evaluated before `reserve`/`hot` so a pool resetting imminently on or under pace is never held back.)*
   3. `reserve`: `effWeekly >= 75.0 && pace > 1.15`
      - Label: `"Running hot · saving rest"`.
   4. `hot`: `pace > 1.15 || effBurst >= 75.0`
      - Label: `"Ahead of pace"`.
   5. `cool`: otherwise.
      - Label: `"Plenty of room"`.

### 5.3 Candidate Filtering, Drift Validation & Skip Decision (`ShouldSkip(poolState, policy, isCritical)`)

Before evaluating quota pacing for each fallback in a lane (in rank order), `engine.Pick()` checks candidate eligibility in order:
1. **Harness enabled:** If `!config.Harnesses[fb.Harness].Enabled`, skip and record in `skipped[]`.
2. **Caller-side constraints (`--harness`, `--exclude`):** If `--harness` is set and `fb.Harness` is not in the allowlist, or if `--exclude` matches `fb.Harness` or `<fb.Harness>:<fb.Model>`, skip and record in `skipped[]` (e.g., `"excluded by --harness filter"` / `"excluded by --exclude filter"`).
3. **Live-catalog model drift validation (§4.6):** If a non-empty cached discovered catalog exists for `fb.Harness` and `fb.Model` is in neither the discovered catalog nor `config.Harnesses[fb.Harness].extra_models`, skip, record in `skipped[]`, and append a warning to `PickResult.Warnings`.
4. **Quota pacing (`ShouldSkip`):** Evaluate the candidate's pool using the truth table below:

| `poolState.Level` | `policy = spread` | `policy = smart` | `policy = quality` |
|---|---|---|---|
| `blocked` | **Skip** (always — even if `critical`) | **Skip** (always — even if `critical`) | **Skip** (always — even if `critical`) |
| `reserve` | **Skip** if `!critical`; **Allow** if `critical` | **Skip** if `!critical`; **Allow** if `critical` | **Skip** if `effWeekly >= 90.0`; else **Allow** |
| `hot` | **Skip** if `!critical`; **Allow** if `critical` | **Allow** | **Allow** |
| `expiring` | **Allow** | **Allow** | **Allow** |
| `cool` | **Allow** | **Allow** | **Allow** |

- **Missing / Stale Telemetry Policy:** If `Source == "none"` or `Stale == true`, **fail open** (treat missing quota as `0%` / `cool`) and attach a non-fatal warning string in `PickResult.Warnings` (e.g., `"claude-code quota telemetry missing; run 'model-buddy setup claude-code'"`). Never break dispatch solely because telemetry hasn't been recorded yet.
- **Forced Fallback:** If *every* eligible fallback (candidates passing checks 1–3 above) is skipped due to quota pressure, select the **first eligible fallback** in the lane, set `forced_fallback: true`, and explain in `reason` that all pools are under pressure. Forced fallback never violates disabled harnesses, caller `--harness`/`--exclude` filters, or drifted-model skips.
- **No Eligible Fallback:** If zero fallbacks pass checks 1–3 (e.g., all disabled, filtered out by `--harness`/`--exclude`, or missing from catalog), return structured error `no_harness_enabled` / `no_eligible_fallback` (CLI exit code `3`).

### 5.4 In-Flight Reservation Store (`inflight.json`)

- Protected by exclusive `flock` on `~/.local/state/model-buddy/inflight.lock` around read-prune-modify-write.
- Schema:
  ```json
  {
    "reservations": [
      { "id": "res_01...", "harness": "claude-code", "pool": "claude-main", "created_at": "2026-12-18T20:00:00Z", "expires_at": "2026-12-18T20:15:00Z" }
    ]
  }
  ```
- **TTL precedence:** `pick --reserve` uses explicit `--ttl <dur>` if provided, otherwise the selected lane's `reserve_ttl` (defaults: `hard=15m`, `everyday=8m`, `quick=2m`, custom=`10m`).
- **Expiration & persistence (no snapshot auto-pruning):**
  - Expired entries (`expires_at <= now`) are pruned on read/write (`Add`, `Release`, `Active`).
  - Active reservations are **never** deleted or ignored when newer telemetry snapshots arrive (`_refresh`, `pick --fresh`, `status --refresh`, `_shim claude-statusline`, Codex JSONL reads, or custom `usage_cmd`). Rapid statusLine redraws or background refreshes often fire milliseconds after `pick --reserve`—before a sub-agent even sends its first prompt—so reservations intentionally persist and err on the cautious side while work is in flight until explicitly released via `model-buddy release <reservation_id>` OR until their per-lane TTL (`expires_at`) expires.
- **Lifecycle commands:**
  - Created automatically on `model-buddy pick --reserve` (returning `reservation_id`) or explicitly via `model-buddy record --harness <h> --pool <p> [--ttl 10m]`.
  - Released early upon sub-agent completion via `model-buddy release <reservation_id>` (flock-protected, atomic rewrite, **idempotent** — exiting `0` if already released, expired, or unknown).

---

## 6. Classifiers (`internal/classifier`)

### 6.1 Interface & Precedence

```go
type ClassifyRequest struct {
    Prompt       string
    ExplicitLane string   // from --lane
    ExplicitTags []string // from --tags
}

type ClassifyResult struct {
    LaneID         string   `json:"lane"`
    MatchedTags    []string `json:"matched_tags"`
    ClassifierUsed string   `json:"classifier"` // "explicit" | "deterministic" | "system_one" | "llm"
    FallbackReason string   `json:"classifier_fallback_reason,omitempty"`
}
```

**Precedence:**
1. If `ExplicitLane != ""`: validate it exists in `config.Lanes` (else return usage error, exit `2`); bypass all classifiers with `ClassifierUsed: "explicit"`.
2. Otherwise run the configured classifier (`deterministic`, `system_one`, or `llm`).
3. **Guaranteed Degradation:** If `system_one` or `llm` errors, times out, returns an unknown lane ID, or is unconfigured/uninstalled, immediately fall back to `FastRulesClassifier` (always evaluating the full untruncated prompt), populate `FallbackReason`, and append the fallback notice to `PickResult.Warnings`—including an actionable `run 'model-buddy setup system-one <active_model> --start' to start the local server` hint on local loopback `connection refused` (never fail `model-buddy pick` due to a classifier outage).

### 6.2 `FastRulesClassifier` (`deterministic`, ~1ms, $0)

- Build searchable text: `strings.ToLower(req.Prompt)` plus all `req.ExplicitTags` (lowercased).
- For each lane in config order, compute `matched_tags`:
  - A tag matches if it appears in `req.ExplicitTags` (exact match) OR in the prompt text:
    - Single-word alphanumeric tags (`^[a-z0-9]+$`): match on ASCII word boundaries (`\b<tag>\b`) to avoid false hits like `"api"` inside `"rapid"`.
    - Multi-word or hyphenated tags (e.g. `"race condition"`, `"root-cause"`): case-insensitive substring match (also matching space/hyphen variants like `root cause` ↔ `root-cause`).
- Scoring & tie-breaking:
  - Explicit `--tags` matches carry weight `2`; prompt matches carry weight `1`.
  - Highest total score wins; ties break by **earliest lane in `config.Lanes` order** (so `hard` beats `everyday` beats `quick` on equal score).
  - If max score is `0`, return `config.DefaultLane` with `MatchedTags: []`.

### 6.3 `SystemOneClassifier` (`system_one`, `~110–180ms`)

- **Canonical TypeSafe `/v1/systemone` HTTP wire protocol** (used by Kev, OpenJev, and Hosted Jev API):
  - `POST <endpoint>` (`Content-Type: application/json`, `Accept: application/json`, optional `Authorization: Bearer <env(api_key_env)>` on non-loopback endpoints only, `state` capped at `4000` UTF-8 runes, timeout `config.Classifier.SystemOne.TimeoutMS`, default `6000ms`):
    ```json
    {
      "state": "Debug race condition in OAuth token refresh and redesign architecture",
      "model": "kev",
      "questions": {
        "lane": {
          "type": "choice",
          "instructions": "Select the lane matching the task's complexity and required reasoning effort, preferring the lightest capable lane.",
          "criteria": {
            "hard": "Hard / Deep Work: Deep reasoning required: ... Examples: architecture, debug, race condition, ...",
            "everyday": "Everyday Coding: Writing or changing code with a clear scope: ... Examples: feature, tests, refactor, ...",
            "quick": "Quick & Light: Trivial, low-effort requests: ... Examples: search, summarize, docs, ..."
          }
        }
      }
    }
    ```
    - Each `criteria` entry is `"<Name>: <description> Examples: <tags>"`, using the lane's effective description (§3.2). A lane with no description sends `"<Name>: <tags>"`; missing tags are likewise omitted.
    - `criteria` keys are serialized in configured lane order (not alphabetically), because the model's answer is sensitive to it. Reordering `lanes` can therefore shift borderline classifications.
    - If `req.ExplicitTags` are supplied, they are appended to `state` as `(tags: ...)`.
    - `model` is sent as `"jev-latest"` when `active_model == "jev-api"`, `"system-one"` when empty, or `active_model` otherwise.
  - Expected response (canonical TypeSafe format):
    ```json
    {
      "model": "kev",
      "answers": {
        "lane": {
          "type": "choice",
          "choice": "hard",
          "confidence": 0.94,
          "matched_tags": ["race condition", "architecture"]
        }
      }
    }
    ```
    - Reads `answers.lane.choice` (falling back to the sole entry in `answers` if differently keyed, and supporting `answer_confidence` in addition to `confidence`).
    - **Legacy fallback:** Also accepts flat `{"selected": "hard", "confidence": 0.94, "matched_tags": [...]}` responses for compatibility with simple mock/custom servers.
    - If `matched_tags` is absent or empty in the response, derives matched tags deterministically from the selected lane's tags.
    - Also supports `local://<id>` executable runners (stdin/stdout JSON using the same request/response schema) for custom verified local artifacts.
- **3-Model Registry, Real Installers & PID-Managed Daemons (`internal/sysone`):**
  - Tracks the 3 catalog models under `~/.local/state/model-buddy/system-one/<id>/` (persisting `manifest.json` atomically after health verification; `laya-onnx` was removed):
    1. **`kev` (`Kev (Qwen3.5 System One)`, badge: `Recommended`)** — `jaredpalmer/kev · Local Qwen3.5 (uv / MLX)`, `~1.6 GB`, `~180ms · $0`, default endpoint `http://127.0.0.1:8009/v1/systemone`. Requires `git` + `uv` on `PATH`; clones `https://github.com/jaredpalmer/kev.git`, runs `uv sync --extra serve`, writes `start.sh`/`stop.sh`, launches `uv run --extra serve python -m kev.serve --run jaredpalmer/kev-0.8b --host 127.0.0.1 --port <port>` as a detached `setsid` daemon (`server.pid`, `server.log`), and waits for HTTP health before succeeding.
    2. **`openjev` (`OpenJev`, badge: `Open weights`)** — `ejhshen/OpenJev · CUDA Python (Qwen3.5-4B)`, `~8 GB`, `~110ms · $0`, default endpoint `http://127.0.0.1:8788/v1/systemone`. Local install requires Linux + NVIDIA CUDA (`nvidia-smi`, `fla-core==0.5.2`); clones `https://github.com/ejhshen/OpenJev.git`, builds `.venv`, installs `.[serve]` + `fla-core==0.5.2`, writes `server.py` + `start.sh`/`stop.sh`, launches a detached `setsid` daemon, and waits for strict HTTP 200 `/health`. Non-loopback `--endpoint` URLs register a remote OpenJev server directly after verifying reachability.
    3. **`jev-api` (`Hosted Jev API (TypeSafe AI)`, badge: `No download`)** — `TypeSafe AI · Hosted /v1/systemone API`, `0 MB`, `~150ms · API $`, default endpoint `https://api.typesafe.ai/v1/systemone`, default `api_key_env: "TYPESAFE_API_KEY"`.
  - **Lifecycle & Honest Health Checks:**
    - `Start()` / `EnsureStarted()` restarts an installed stopped local daemon from `start.sh` and verifies health; `Remove()` cleanly sends `SIGTERM` (escalating to `SIGKILL` after 2s) via `server.pid` before deleting the model directory.
    - `Status()` reports `healthy: true` only when live checks pass: for local HTTP daemons, an actual HTTP probe (`400ms` timeout) succeeds (`GET /v1/models` for `kev` to avoid `404` spam in `server.log`; `GET /health` for `openjev`); for `jev-api`, the configured `api_key_env` environment variable is non-empty (and `/health` responds if loopback); for `local://` runners, an executable runner binary exists on disk.
    - Custom prebuilt artifact downloads verify SHA-256 digests (`DownloadAndVerify`) before atomic rename.

### 6.4 `HarnessLLMClassifier` (`llm`, ~1–2s, M3)

- Invokes the configured fast harness model non-interactively (e.g., `agy -p --model <m> --effort <e> --output-format json "<prompt>"`, `claude -p --model <m> --output-format json "<prompt>"`, or `codex exec --ephemeral --skip-git-repo-check -s read-only --model <m> [-c model_reasoning_effort=<e>] "<prompt>"`) with `timeout_ms` (default `4000ms`).
- The prompt carries the same complexity instruction as §6.3, then each lane's ID, name, effective description (when it has one) and tags, and demands a strict JSON object `{"lane":"<id>","matched_tags":[...]}`.
- Parses first valid JSON object from response; validates `lane` exists in `config.Lanes`; any failure degrades to `FastRulesClassifier`.

---

## 7. CLI Contract (`cmd/model-buddy`)

### 7.1 Subcommands

| Command | Flags | Behavior |
|---|---|---|
| `model-buddy pick` | `--lane <id>`, `--prompt <str\|->`, `--tags <a,b>`, `--harness <id>` *(repeatable)*, `--exclude <harness[:model]>` *(repeatable)*, `--critical`, `--reserve`, `--ttl <dur>`, `--fresh`, `--format <json\|text\|env\|flags>`, `--json`, `--config <path>` | Runs `engine.Pick()` with SWR quota caching (or synchronous refresh with `--fresh`), caller-side constraints, and live-catalog drift validation; optionally records an in-flight reservation and outputs in the requested format. |
| `model-buddy status` | `--refresh`, `--json`, `--config <path>` | Displays enabled harnesses, discovered model counts, per-pool weekly/5h usage, pace level, active in-flight count, staleness warnings, and live-catalog model drift warnings. |
| `model-buddy ui` | `--port <int>` (default `4317`), `--host <ip>` (default `127.0.0.1`), `--no-open`, `--config <path>` | Serves embedded Quiet Utility Web UI + local HTTP API; opens browser unless `--no-open`. |
| `model-buddy update` | `--check`, `--yes` / `-y`, `--version <X.Y.Z>`, `--json` | Self-updater (`internal/update`). Resolves the latest release via the `HEAD https://github.com/crathgeb/model-buddy/releases/latest` redirect (no REST API rate limit), downloads `model-buddy_<version>_<os>_<arch>.tar.gz` + `checksums.txt`, verifies SHA-256, and atomically replaces the running binary under an exclusive `flock` on its parent directory (candidate must report the target via `version --json` before the rename; downgrades are refused). Homebrew Cellar installs delegate to `brew update` / `brew info --json=v2` / `brew upgrade`. `--check` and `--version` are mutually exclusive; `--json` requires `--check` or `--yes`. Exit `0` ok, `1` network/install error, `2` bad flags/version or downgrade. `pick`, `status`, `release` and `record` never perform update checks (offline invariant). |
| `model-buddy setup <target>` | `claude-code [--uninstall] [--settings <path>] [--json]`, `antigravity [--json]`, `codex [--json]`, `system-one <id> [--remove \| --start] [--api-key-env <ENV>] [--endpoint <url>] [--config <path>] [--json]` | Configures local telemetry shims, verifies live CLI adapters (`antigravity`, `codex`), or installs/starts/removes System One models (`kev`, `openjev`, `jev-api`). |
| `model-buddy record` | `--harness <id>`, `--pool <id>`, `--ttl <dur>` (default `10m`), `--json` | Explicitly records an in-flight dispatch reservation in `inflight.json` and prints its `reservation_id`. |
| `model-buddy release <reservation_id>` | `--json` | Removes `<reservation_id>` from `inflight.json` under exclusive `flock`. **Idempotent**: exits `0` if already released, expired, or not found. |
| `model-buddy version` *(aliases: `--version`, `-v`)* | `--json` | Prints `model-buddy <version>` (plus `(<commit>)` when commit metadata is present via `-ldflags` or `runtime/debug.ReadBuildInfo()` `vcs.revision` short SHA), or structured JSON `{"version","commit"?:...,"build_date"?:...}` with `--json`. |
| `model-buddy _refresh` | `--harness <id>` *(internal)* | Detached background SWR revalidator. Acquires non-blocking `flock` on `~/.local/state/model-buddy/refresh-<harness>.lock` (exiting `0` immediately if locked), runs `FetchQuota()`, and atomically writes `usage/<harness>.json` (preserving active in-flight reservations). |
| `model-buddy _shim claude-statusline` | *(internal)* | Reads Claude Code statusline JSON from `stdin` and atomically writes `usage/claude-code.json` (preserving active in-flight reservations). |

### 7.2 `model-buddy pick` Input Ergonomics, Formats & JSON Schema

- **Stdin prompt (`--prompt -`):** Reads the prompt text from `stdin`, capped at `64 KiB` (`65536` bytes via `io.LimitReader`). If input exceeds `64 KiB`, truncates cleanly at the cap and appends a non-fatal warning to `warnings`.
- **Caller-side filters:**
  - `--harness <id>` (repeatable): restrict selection to the specified harness ID(s). Unknown harness IDs fail with exit code `2`.
  - `--exclude <harness[:model]>` (repeatable): exclude an entire harness (`--exclude claude-code`) or a specific model (`--exclude antigravity:gemini-4-neon`).
  - Candidates removed by `--harness` or `--exclude` are recorded in `skipped[]` with their filter reason.
- **Output formats (`--format <json|text|env|flags>`):**
  - `text` *(default)*: concise human-readable summary of the picked harness/model/effort, lane, and reason.
  - `json` *(shorthand: `--json`; passing `--json` together with a non-`json` `--format` exits `2`)*: full structured `PickResult` JSON (schema below).
  - `env`: POSIX shell-safe single-quoted `KEY=VALUE` assignments suitable for `eval "$(model-buddy pick --format env ...)"` (`MODEL_BUDDY_HARNESS`, `MODEL_BUDDY_MODEL`, `MODEL_BUDDY_EFFORT`, `MODEL_BUDDY_LANE`, `MODEL_BUDDY_QUOTA_POOL`, `MODEL_BUDDY_RESERVATION_ID`, `MODEL_BUDDY_CLI_FLAGS`, `MODEL_BUDDY_COMMAND`).
  - `flags`: shell-safe space-separated `cli_flags` string (e.g. `--model gemini-4-neon-high`) for direct flag interpolation.

**`model-buddy pick --format json` (or `--json`) Output Schema:**

```json
{
  "harness": "antigravity",
  "model": "gemini-4-neon",
  "effort": "high",
  "quota_pool": "agy-gemini",
  "lane": "hard",
  "matched_tags": ["architecture", "debug", "race condition"],
  "classifier": "deterministic",
  "classifier_fallback_reason": "",
  "critical": false,
  "forced_fallback": false,
  "reserved": true,
  "reservation_id": "res_01jfa9w2k8x7b3q4m5n6p7r8s9",
  "cli_flags": ["--model", "gemini-4-neon-high"],
  "command": ["agy", "--model", "gemini-4-neon-high"],
  "reason": "Stepped to fallback #2 because Claude Code · Claude Opus (alias) was skipped: its quota pool is 80% used with 3.5 days left—saving the rest for Critical tasks.",
  "skipped": [
    {
      "rank": 1,
      "harness": "claude-code",
      "model": "opus",
      "effort": "high",
      "quota_pool": "claude-main",
      "reason": "its quota pool is 80% used with 3.5 days left—saving the rest for Critical tasks"
    }
  ],
  "fallbacks": [
    { "harness": "antigravity", "model": "claude-opus-5-5", "effort": "high", "quota_pool": "agy-claude" }
  ],
  "warnings": []
}
```

- `reservation_id` is populated when `reserved: true` (and `""` / omitted when `--reserve` is not set).
- `command` is the full executable argv slice `[adapter.Binary(), cli_flags...]` (e.g., `["agy", "--model", "gemini-4-neon-high"]` or `["claude", "--model", "opus", "--effort", "high"]`).

### 7.3 Exit Codes

- `0`: Success.
- `1`: Runtime / IO / unexpected internal error, including filesystem or permission errors reading `config.yaml` (`config.ErrConfigRead` / `config.IsReadError`) across `pick`, `status`, `setup system-one`, and `ui` (message on `stderr`; when `--format json` or `--json` is set, also emits `{"error":"..."}` on `stdout`).
- `2`: Invalid CLI flags (including conflicting `--json` + `--format`, unknown `--harness`, invalid `--ttl`), unknown `--lane`, or invalid `config.yaml` YAML syntax / schema validation (`config.ErrConfigInvalid`).
- `3`: `no_harness_enabled` / `no_eligible_fallback` (no enabled, unexcluded, catalog-valid fallback remains in selected lane).

---

## 8. Embedded Web UI & Local HTTP API (`internal/ui`)

### 8.1 Security, Serving & Shipped UI Behavior

- Binds strictly to `127.0.0.1:<port>` by default (refuses non-loopback unless explicitly passed `--host`).
- Rejects mutating requests (`PUT`, `POST`, `DELETE`, `PATCH`) whose `Origin` header (when present) is not `http://127.0.0.1:<port>`, `http://localhost:<port>`, `http://[::1]:<port>`, or the explicitly bound host on the same port (`403 Forbidden`).
- Static assets in `internal/ui/assets/` (`index.html`, `app.css`, `app.js`) are embedded via `//go:embed assets/*` and styled with the **Quiet Utility** design system (left navigation, slide-out mobile drawer `≤ 960px`, Stone Light `data-theme="light"` + Soft Graphite Dark `data-theme="dark"` persisted in `localStorage`; see [DESIGN.md](../DESIGN.md)).
- **Harnesses page UX:**
  - Header `Refresh all` button plus compact per-card icon-only Refresh button next to the enable/disable switch (`POST /api/harnesses/{id}/refresh`).
  - Bottom-anchored `.harness-bottom` keeps the collapsible `N models discovered` drawer and telemetry status/actions pinned to the bottom of every card.
  - One-click interactive telemetry shim setup & uninstall for `claude-code` (`POST` / `DELETE /api/harnesses/{id}/setup`), driven by `HarnessView.setup`.
  - Automatic live telemetry polling (`3s` interval while tab is visible, plus immediate recheck on `visibilitychange` / window `focus`) whenever an installed telemetry shim is awaiting its first live reading (`source == "none"`), surfacing an inline `"Listening for live telemetry..."` indicator and a toast once live quota arrives.

### 8.2 HTTP Endpoints

| Method & Path | Request Body | Response (`200 OK`) |
|---|---|---|
| `GET /` | — | Embedded Quiet Utility `index.html` |
| `GET /assets/*` | — | Embedded static assets (`app.css`, `app.js`) |
| `GET /api/config` | — | `{ "config": <Config>, "config_path": "...", "yaml": "...", "starter_lanes": [<lane id>] }`. `starter_lanes` had no saved models and were filled from discovery for display (§3.3) |
| `PUT /api/config` | `<Config>` JSON | Validates & atomically writes `config.yaml`; returns `{ "ok": true, "config": <Config>, "yaml": "...", "starter_lanes": [...] }` (`400` on validation error with `{"error":"..."}`) |
| `GET /api/harnesses` | — | `{ "harnesses": [ { "id", "name", "enabled", "source_label", "discovery_cmd", "last_synced", "pools": [<PoolState>], "models": [<ModelSpec>], "models_stale", "warnings": [...], "setup"?: { "supported", "installed", "action_label"?, "description"? } } ] }` |
| `POST /api/harnesses/{id}/refresh` | — | Forces live `DiscoverModels()` + `FetchQuota()` bypassing cache; returns updated `<HarnessView>` (`404` unknown ID) |
| `POST /api/harnesses/{id}/setup` | — | Installs/updates interactive telemetry shim (`claude-code`); returns `{ "ok": true, "setup": <ClaudeSetupResult>, "harness": <HarnessView> }` (`400` unsupported harness, `404` unknown ID) |
| `DELETE /api/harnesses/{id}/setup` | — | Uninstalls interactive telemetry shim (`claude-code`) and restores upstream `statusLine`; returns `{ "ok": true, "setup": <ClaudeSetupResult>, "harness": <HarnessView> }` (`400` unsupported harness, `404` unknown ID) |
| `GET /api/version` | — | `{ "version", "commit", "build_date", "installed_version", "restart_required" }` (`Cache-Control: no-store`). `installed_version` is the binary now on disk; `restart_required` is true when it is newer than the running server, and the UI then shows a Restart card |
| `GET /api/update` | Query: `refresh=1` forces a live check | `{ "current_version", "latest_version", "update_available", "release_url", "checked_at", "cached" }` using the 6h `update-check.json` cache; `502` JSON on lookup failure |
| `POST /api/update` | `{ "version": "X.Y.Z" }` *(strict JSON; Origin-guarded and loopback TCP peer only, `403` otherwise)* | `200 {"status":"up_to_date"}` if already on that version; `202 {"status":"restarting","version"}` after a verified install, then the server shuts down and `syscall.Exec`s the new binary (install lock held until exec); `400` bad body, `409` downgrade or update in progress, `502` release/checksum error, `500` install error |
| `GET /api/quota` | — | `{ "pools": [<PoolState>], "inflight_count": N }` |
| `POST /api/simulate` | `{ "prompt": "...", "critical": false, "policy": "smart", "classifier": "deterministic", "default_lane"?: "...", "llm"?: {...}, "system_one"?: {...}, "lanes": [...], "enabled": {...}, "pools": { "<pool_id>": { "used": 80, "days_left": 3.5, "burst_5h": 30 } } }` | Runs `engine.Simulate()` (pure in-memory, never writes `inflight.json` or `audit.jsonl`) and returns full `PickResult` + generated `yaml` preview (plus optional `error` string if no eligible fallback) |
| `GET /api/audit` | Query params: `limit` (default `100`, max `1000`), `lane`, `harness`, `q` | Returns newest-first audit entries and aggregates: `{ "entries": [<AuditEntry>], "total": N, "filtered": M, "summary": { "by_harness": {...}, "by_lane": {...}, "fallbacks": K, "errors": E } }` |
| `DELETE /api/audit` | — *(CSRF Origin-guarded)* | Atomically clears `audit.jsonl` under `audit.lock` and returns `{ "ok": true }` |
| `GET /api/system-one` | — | `{ "active": "<id>", "models": [ { "id", "name", "badge", "runtime", "size", "latency", "installed", "active", "healthy", "endpoint"?, "api_key_env"? } ] }` |
| `POST /api/system-one/{id}/install` | `{ "api_key_env"?: "...", "endpoint"?: "..." }` | Runs real installer/daemon startup (or hosted API configuration), updates `config.yaml`, and returns updated `<StatusSnapshot>` |
| `POST /api/system-one/{id}/start` | `{ "activate"?: true }` | Starts an installed stopped local System One daemon (`EnsureStarted`), optionally marks it active in `config.yaml`, and returns updated `<StatusSnapshot>` |
| `DELETE /api/system-one/{id}` | — | Stops running daemon (if any), removes installed System One model files, clears `active_model`/`endpoint` if active, and returns updated `<StatusSnapshot>` |

---

## 9. Agent Integration & Deferred MCP Server

`model-buddy` is **CLI-first**: coding agents integrate directly with the `model-buddy` CLI (`pick --json`, `status --json`, `release`) via the installable agent plugin and skill in `plugin/`.

> **Note (MCP Server Deferred):** The stdio MCP server (`model-buddy mcp` / `internal/mcp`) was removed in favor of the CLI-first skill workflow to keep the binary minimal (`gopkg.in/yaml.v3` and `golang.org/x/sys` only) and avoid extra server lifecycle overhead. If an MCP server is revisited in the future, it can wrap the same `internal/engine` package (`recommend_model`, `quota_status`, `list_lanes`).

---

## 10. Verification Matrix & Milestone Acceptance Criteria

### M1 — Go Core Engine, Adapters & CLI (`pick`, `status`, `setup`, `record`, `release`)
- `go test ./...` passes with `-race` enabled.
- Unit tests cover **all Option C pacing edge cases**:
  1. Cool mid-week → selects #1.
  2. `smart` mid-week hot (`80%`, `3.5d` left, `critical=false`) → skips #1 (`reserve`), picks #2.
  3. `smart` mid-week hot (`80%`, `3.5d` left, `critical=true`) → overrides reserve, picks #1.
  4. Use-it-or-lose-it (`80%`, `0.3d` left, `pace <= 1.0`) → picks #1 (`expiring`).
  5. 5h burst cap (`burst5h=92%`, `weekly=40%`, `critical=true`) → hard-blocks #1, picks #2.
  6. `spread` early pace (`60%` on day 3, `pace > 1.15`, `critical=false`) → spills to #2.
  7. `quality` mid-week (`80%` → allows #1; `91%` → skips #1).
  8. Forced fallback when all eligible pools are blocked → picks #1 eligible with `forced_fallback: true`.
  9. Expired `resets_at` timestamp in cache → treated as `0%` fresh window.
  10. Parallel race test: 20 concurrent goroutines calling `pick --reserve` serialize cleanly via `flock`, accumulate in-flight counts without corruption, and trigger spill-over once effective usage crosses reserve threshold.
- **SWR quota caching tests:**
  - `age <= 60s` (`FreshTTL`) serves cached snapshot without invoking `agy usage --json` or spawning `_refresh`.
  - `60s < age <= 30m` (`SWRWindow`) returns immediately (`<5ms`) from cache + active in-flight count and triggers detached `model-buddy _refresh --harness <id>`.
  - Non-blocking `flock` on `refresh-<harness>.lock` deduplicates concurrent `_refresh` invocations cleanly (second instance exits `0` without running `FetchQuota`), and blocking `flock` + `QuotaModeSWR` cache freshness re-check deduplicates concurrent cold-cache `status` / `pick` refreshes into a single `agy usage --json` call.
  - `age > 30m` or `pick --fresh` performs a synchronous refresh (falling back to stale cache with warning on error).
- **Config error classification tests:**
  - `config.Load()` classifies OS read/permission I/O errors as `ErrConfigRead` (`IsReadError == true`, CLI exit `1`) separately from YAML syntax or schema validation errors (`ErrConfigInvalid`, CLI exit `2`) across `pick`, `status`, `setup system-one`, and `ui`.
- **Caller-side constraints & shell ergonomics tests:**
  - Repeatable `--harness <id>` and `--exclude <harness[:model]>` filter candidates and populate `skipped[]` with filter reasons; filtering out all candidates exits `3` (never overridden by forced fallback).
  - `--prompt -` reads prompt from `stdin` and enforces the `64 KiB` cap (truncating cleanly with warning when exceeded).
  - `--format json|text|env|flags` (plus `--json` shorthand and conflicting-flag exit `2`), verifying `command` argv array and `reservation_id` in JSON output and POSIX shell-safe quoting in `env`/`flags`.
  - `--ttl <dur>` overrides per-lane `reserve_ttl`.
- **In-flight reservation lifecycle tests:**
  - Per-lane default `reserve_ttl` (`hard=15m`, `everyday=8m`, `quick=2m`, custom=`10m`) applied when `--ttl` is omitted, and config validation rejects non-positive/invalid `reserve_ttl`.
  - `model-buddy release <reservation_id>` removes the reservation atomically under `flock` and is idempotent on already-released or unknown IDs (exit `0`).
  - Persistence across telemetry updates: saving a newer quota snapshot (e.g., `IngestStatusline` 100ms after `Add`, `_refresh`, Codex JSONL reads, or custom `usage_cmd`) never deletes or ignores active reservations (`created_at <= snapshot.fetched_at`); reservations remain counted until explicitly released via `model-buddy release <id>` or expired past `expires_at`.
- **Live-catalog model drift validation tests:**
  - With a non-empty cached discovered catalog, candidates missing from both discovered catalog and `extra_models` are skipped (recorded in `skipped[]` + `PickResult.Warnings`) and flagged in `model-buddy status` warnings.
  - Candidates listed in `extra_models` pass validation even if absent from discovered catalog.
  - Missing or empty cached discovered catalog fails open without skipping candidates.
- Adapter unit tests using recorded golden fixtures from real `agy models` (with `\r` spinners), `agy usage --json` (including omitted `reset_time`), `~/.claude/settings.json` (`modelSettings`), and Claude `statusLine` JSON.
- Non-destructive `setup claude-code` test verifying an existing `statusLine.command` is preserved, chained on stdin/stdout, backed up, and cleanly uninstalled.
- `FastRulesClassifier` tests: word-boundary matching (`api` does not match `rapid`), multi-word & hyphenated tags, richer default tag coverage across `hard`/`everyday`/`quick`, explicit `--lane` / `--tags` precedence, tie-breaking order, and default lane fallback.

### M2 — Embedded Web UI (`model-buddy ui`)
- Single binary serves Quiet Utility UI via `embed.FS` (matches [DESIGN.md](../DESIGN.md) tokens & 6 left-navigated pages: Harnesses, Routing Lanes, Quota Policy, Classification, Try It Out, and Audit Log).
- `httptest` suite covers `GET/PUT /api/config` (valid & invalid), `GET /api/harnesses`, `POST /api/harnesses/{id}/refresh`, `GET /api/quota`, `POST /api/simulate` (verifying zero side effects on `inflight.json` and `audit.jsonl`), `GET /api/audit` (empty, populated, filters, summary), `DELETE /api/audit` (same-origin OK, cross-origin `403`), and cross-origin `403` rejection.
- UI wired end-to-end to real `/api/*` endpoints (no hardcoded fake save or fake simulation).

### M3 — System One & Harness LLM Classifiers
- `SystemOneClassifier` tests with `httptest` mock TypeSafe `/v1/systemone` server: valid classification (`answers.lane.choice` and legacy `selected` fallback), `4000`-rune UTF-8 `state` truncation with full-prompt deterministic fallback, loopback `Authorization` header suppression, timeout degradation (`6000ms` default) → `FastRulesClassifier` with `classifier_fallback_reason` surfaced in `PickResult.Warnings` (plus local `--start` hint on loopback `connection refused`), HTTP 500 degradation, invalid lane ID degradation.
- `HarnessLLMClassifier` tests with fake CLI stub: valid JSON parse, malformed output degradation, timeout degradation.
- `internal/sysone` 3-model catalog (`kev`, `openjev`, `jev-api`), real installer/daemon lifecycle, Kev `/v1/models` vs. OpenJev `/health` probes, SHA-256 verification, remove, and honest health check tests + Step 4 UI endpoints (`/api/system-one`, `/install`, `/start`, `DELETE`) wired end-to-end.

### M4 — Extensibility & Agent Packaging
- Codex CLI adapter (`~/.codex/sessions/` JSONL `rate_limits` parser) and generic custom shell harness adapter (`command` returning JSON catalog/usage).
- CLI-first agent plugin & marketplace packaging (`plugin/`, `.claude-plugin/marketplace.json`) validated with `agy plugin validate --strict ./plugin` and `claude plugin validate`. *(The earlier `model-buddy mcp` stdio server was removed/deferred in favor of CLI-first integration.)*
