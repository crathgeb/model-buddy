# model-buddy

> **Status:** Milestones **M0–M4 complete** — single-binary Go application shipped.

**model-buddy** is a fast, local, single-binary **Go** router that orchestrating AI agents and shell scripts call before spawning a sub-agent to choose the best **`(harness, model, effort)`** tuple for a task.

It solves two problems at once:
1. **Task-to-model routing:** Classifies incoming prompts or tags into configurable routing lanes with ordered `(harness, model, effort)` fallbacks—using pure Go **Fast Rules** (`~1ms`), local/hosted **System One** decision models (`~110–180ms`), or a **Harness LLM** (`~1–2s`), all sharing the same lane tags.
2. **Per-pool subscription quota pacing:** Tracks live per-pool weekly and 5-hour burst windows across harnesses, smooths parallel sub-agent bursts with short-TTL `flock`-protected in-flight reservations, and shifts non-critical work to backups when a pool runs ahead of pace while reserving headroom for **Critical** tasks.

Zero external runtime dependencies are required for the core CLI, Fast Rules classifier, MCP server, and embedded Web UI (`embed.FS`).

---

## Install & Build

Requires **Go 1.25+**.

```bash
go build -o ~/.local/bin/model-buddy ./cmd/model-buddy
```

Ensure `~/.local/bin` is on your `PATH`, then verify:

```bash
model-buddy --help
```

---

## Quickstart

### 1. Configure via the embedded Web UI

```bash
model-buddy ui
```

Opens the local Atelier Press 5-step wizard at `http://127.0.0.1:4317` (bound strictly to loopback by default):
1. **Harnesses** — Enable harnesses, refresh live model catalogs & quota pools, and install/uninstall the Claude Code statusLine telemetry shim with one click (with automatic live telemetry polling).
2. **Routing Lanes** — Edit lane tags and drag/reorder cascading `Harness → Model → Effort` fallbacks.
3. **Quota Policy** — Choose `spread`, `smart` *(Recommended)*, or `quality`.
4. **Decision Making** — Choose **Fast Rules**, **System One** (with one-click installers & daemon management), or **Harness LLM**.
5. **Try It Out** — Simulate prompts and per-pool quota scenarios in memory before saving `~/.config/model-buddy/config.yaml`.

### 2. Inspect live harnesses & quota pools

```bash
model-buddy status
model-buddy status --refresh --json
```

### 3. Pick a `(harness, model, effort)` tuple

```bash
model-buddy pick --prompt "Debug race condition in OAuth token refresh" --json
```

Use `--reserve` to record an in-flight dispatch reservation and `model-buddy release <reservation_id>` when the sub-agent completes:

```bash
eval "$(model-buddy pick --prompt "Implement billing webhook tests" --reserve --format env)"
echo "Dispatching: $MODEL_BUDDY_COMMAND (pool=$MODEL_BUDDY_QUOTA_POOL)"
# ... run sub-agent ...
model-buddy release "$MODEL_BUDDY_RESERVATION_ID"
```

---

## CLI Reference

### Commands & Flags

| Command | Flags / Arguments | Purpose |
|---|---|---|
| `model-buddy pick` | `--lane <id>`, `--prompt <str\|->`, `--tags <a,b>` *(repeatable)*, `--harness <id>` *(repeatable)*, `--exclude <harness[:model]>` *(repeatable)*, `--critical`, `--reserve`, `--ttl <dur>`, `--fresh`, `--format <json\|text\|env\|flags>`, `--json`, `--config <path>` | Classify task, evaluate per-pool quota pacing & catalog drift, optionally reserve in-flight capacity, and print the dispatch recommendation. |
| `model-buddy release` | `<reservation_id> [--json]` | Atomically release an in-flight reservation early (idempotent; exits `0` if already released, expired, or unknown). |
| `model-buddy status` | `--refresh`, `--json`, `--config <path>` | Show active policy, classifier mode, in-flight count, per-harness model counts, per-pool weekly/5h pace status, and staleness/drift warnings. |
| `model-buddy ui` | `--port <int>` *(default `4317`)*, `--host <ip>` *(default `127.0.0.1`)*, `--no-open`, `--config <path>` | Serve the embedded Atelier Press 5-step Web UI and local HTTP API. |
| `model-buddy mcp` | `--config <path>` | Run the stdio MCP server (`recommend_model`, `quota_status`, `list_lanes`). |
| `model-buddy setup` | `claude-code [--uninstall] [--settings <path>] [--json]`<br>`antigravity [--json]`<br>`system-one <id> [--remove \| --start] [--api-key-env <ENV>] [--endpoint <url>] [--config <path>] [--json]` | Install/uninstall the non-destructive Claude Code statusLine telemetry shim, verify Antigravity CLI discovery/usage, or install/start/remove System One models (`kev`, `openjev`, `jev-api`). |
| `model-buddy record` | `--harness <id> --pool <id> [--ttl 10m] [--json]` | Explicitly record a short-TTL in-flight reservation in `inflight.json` and return its `reservation_id`. |

### Copy-Paste Examples

```bash
# JSON recommendation with stdin prompt (capped cleanly at 64 KiB)
echo "Refactor SQLite migration lock handling" | model-buddy pick --prompt - --json

# Explicit lane (bypasses classifier) + critical reserve override
model-buddy pick --lane hard --critical --reserve --json

# Restrict to specific harness or exclude a harness / harness:model
model-buddy pick --prompt "Write unit tests" --harness antigravity --exclude antigravity:claude-sonnet-5-5 --format json

# Direct CLI flags interpolation
FLAGS="$(model-buddy pick --prompt "Quick typo fix in README" --format flags)"
echo "$FLAGS"

# POSIX shell-safe env variables (for eval)
eval "$(model-buddy pick --prompt "Audit auth middleware" --reserve --ttl 12m --format env)"
# Exports: MODEL_BUDDY_HARNESS, MODEL_BUDDY_MODEL, MODEL_BUDDY_EFFORT,
#          MODEL_BUDDY_LANE, MODEL_BUDDY_QUOTA_POOL, MODEL_BUDDY_RESERVATION_ID,
#          MODEL_BUDDY_CLI_FLAGS, MODEL_BUDDY_COMMAND

# Force synchronous quota refresh (bypass 60s fresh / 30m SWR cache)
model-buddy pick --prompt "Profile memory leak" --fresh --json

# Explicit reservation & idempotent release
RES_ID="$(model-buddy record --harness claude-code --pool claude-main --ttl 10m)"
model-buddy release "$RES_ID"

# One-time harness telemetry & System One setup
model-buddy setup claude-code
model-buddy setup antigravity
model-buddy setup system-one kev
```

### Output Formats (`--format`)

- **`text`** *(default)* — Concise human-readable summary (`Harness`, `Model`, `Lane`, `Pool`, `Command`, optional `Reserve`, `Reason`, `Warning`).
- **`json`** *(or shorthand `--json`)* — Full structured `PickResult` JSON including `harness`, `model`, `effort`, `quota_pool`, `lane`, `matched_tags`, `classifier`, `classifier_fallback_reason`, `critical`, `forced_fallback`, `reserved`, `reservation_id`, `cli_flags`, `command`, `reason`, `skipped`, `fallbacks`, and `warnings`.
- **`env`** — POSIX single-quoted `MODEL_BUDDY_*` assignments for `eval "$(model-buddy pick --format env ...)"`.
- **`flags`** — Shell-safe space-separated `cli_flags` string (e.g. `--model gemini-4-neon-high`).

### Exit Codes

| Code | Meaning |
|---|---|
| `0` | Success. |
| `1` | Runtime, I/O, or unexpected internal error (also emits `{"error":"..."}` on `stdout` when JSON output is active). |
| `2` | Invalid CLI flags (including conflicting `--json` + non-`json` `--format`, unknown `--harness`, invalid `--ttl`), unknown `--lane`, or invalid `config.yaml`. |
| `3` | `no_eligible_fallback` — zero enabled, unexcluded, catalog-valid fallbacks remain in the selected lane. |

---

## Stdio MCP Server

`model-buddy mcp` runs an MCP server over `stdio` (newline-delimited JSON-RPC 2.0 on `stdin`/`stdout`, with all warnings and logs strictly routed to `stderr`).

### Exposed Tools

- **`recommend_model`** — Selects the best `(harness, model, effort)` tuple (`prompt`, optional `lane`, `tags`, `critical` [default `false`], `reserve` [default `true`]). Returns the same JSON structure as `model-buddy pick --json`.
- **`quota_status`** — Returns live per-pool weekly and 5-hour quota usage, pace status, reset times, active in-flight counts, and drift warnings across enabled harnesses (`refresh` [default `false`]).
- **`list_lanes`** — Returns `default_lane`, `quota_policy`, `classifier_mode`, and configured routing `lanes` with their tags and ordered fallbacks.

### MCP Client Configuration Snippet

```json
{
  "mcpServers": {
    "model-buddy": {
      "command": "model-buddy",
      "args": ["mcp"]
    }
  }
}
```

Pass `--config /path/to/config.yaml` in `args` if you want to pin a custom config file.

---

## Classifiers

All classifiers use the **Routing Lane tags** from `config.yaml` as their single source of truth. Passing `--lane <id>` always bypasses classification (`classifier: "explicit"`).

| Mode (`classifier.mode`) | Latency / Cost | Behavior |
|---|---|---|
| **Fast Rules** (`deterministic`, default) | `~1ms · $0` | Pure Go word-boundary and multi-word/hyphenated tag matcher against `--prompt` and `--tags` (explicit tags weighted `2×`, ties break by lane order, zero matches fall back to `default_lane`). |
| **System One** (`system_one`) | `~110–180ms` | Sends lane criteria over the TypeSafe `/v1/systemone` HTTP wire protocol (`timeout_ms: 2500` default) to a local daemon or hosted API. |
| **Harness LLM** (`llm`) | `~1–2s · quota` | Invokes a configured fast model via `agy -p` or `claude -p` (`--output-format json`, `timeout_ms: 4000` default) and parses strict `{"lane":...,"matched_tags":[...]}` JSON. |

**Automatic Fallback Guarantee:** If **System One** or **Harness LLM** is unconfigured, stopped, unreachable, times out, returns malformed JSON, or returns an unknown lane ID, `model-buddy` immediately degrades to **Fast Rules** (`classifier: "deterministic"`) and records the cause in `classifier_fallback_reason`—never failing a dispatch.

### System One Model Catalog

Install, start, or remove from Step 4 of `model-buddy ui` or via `model-buddy setup system-one <id>`:

| ID | Model | Badge | Runtime & Install | Size | Latency / Cost | Default Endpoint |
|---|---|---|---|---|---|---|
| `kev` | **Kev (Qwen3.5 System One)** | `Recommended` | `jaredpalmer/kev` via `git` + `uv` (MLX / local Python daemon) | `~1.6 GB` | `~180ms · $0` | `http://127.0.0.1:8009/v1/systemone` |
| `openjev` | **OpenJev** | `Open weights` | `ejhshen/OpenJev` (`Qwen3.5-4B`, Linux + NVIDIA CUDA `fla-core`, or remote `--endpoint`) | `~8 GB` | `~110ms · $0` | `http://127.0.0.1:8788/v1/systemone` |
| `jev-api` | **Hosted Jev API (TypeSafe AI)** | `No download` | Hosted TypeSafe AI `/v1/systemone` API (`TYPESAFE_API_KEY` env var) | `0 MB` | `~150ms · API $` | `https://api.typesafe.ai/v1/systemone` |

Local models (`kev`, `openjev`) run as PID-managed detached daemons (`start.sh`, `stop.sh`, `server.pid`, `server.log`) with real HTTP health checks. Restart a stopped daemon with `model-buddy setup system-one kev --start` (or click **Start** in the Web UI).

---

## Harnesses

Built-in adapters registered automatically:

- **`claude-code`** (`claude`) — Discovers stable aliases (`opus`, `sonnet`, `haiku`, plus `fable` when observed) augmented by `~/.claude/settings.json` (`modelSettings`) and observed telemetry. Live quota is captured via a non-destructive statusLine shim (`model-buddy setup claude-code`, or one-click setup in UI Step 1) that preserves and chains any existing `statusLine.command` with automatic backup and `--uninstall`.
- **`antigravity`** (`agy`) — Dynamically discovers models and effort levels via `agy models` and per-pool weekly/5h quota via `agy usage --json` (separating `agy-gemini` and `agy-claude` pools), backed by a Stale-While-Revalidate cache (`60s` fresh / `30m` SWR with `flock`-deduplicated background refresh).
- **`codex`** (`codex`) — Discovers Codex CLI baseline models (`gpt-5.3-codex`, `gpt-5.2-codex`, `gpt-5.1-codex`, `gpt-5.1-codex-mini`, `o3`, `o4-mini`) plus observed session models and parses live `rate_limits` directly from recent `~/.codex/sessions/**/*.jsonl` logs. Formats reasoning effort via `-c model_reasoning_effort=<effort>`.

### Custom Shell Harnesses (`type: "custom"`)

Plug any CLI tool into `model-buddy` by adding a `type: custom` entry to `~/.config/model-buddy/config.yaml`:

```yaml
harnesses:
  my-cli:
    enabled: true
    type: custom
    display_name: My Local CLI
    binary: my-cli
    discover_cmd: my-cli models --json
    usage_cmd: my-cli usage --json
    timeout_ms: 5000
    model_flag: --model
    effort_flag: --effort
    default_pool: my-cli-main
    source_label: my-cli usage --json
    extra_models: []
```

`discover_cmd` returns JSON (`{"models":[{"id":"...","label":"...","pool_id":"...","efforts":["low","high"]}],"pools":[...]}` or a top-level model array); `usage_cmd` returns JSON (`{"pools":[{"pool_id":"...","weekly_used_pct":42,"weekly_reset_at":"...","burst_5h_pct":15}]}` or a single object/array). Failures fail open cleanly.

---

## Storage Paths

All paths honor `XDG_CONFIG_HOME` and `XDG_STATE_HOME` with secure defaults (`0700` dirs, `0600` files, atomic write-fsync-rename):

| Purpose | Default Path |
|---|---|
| User configuration | `~/.config/model-buddy/config.yaml` |
| Cached quota snapshots | `~/.local/state/model-buddy/usage/<harness>.json` |
| Cached model catalogs | `~/.local/state/model-buddy/models/<harness>.json` |
| In-flight reservations & lockfile | `~/.local/state/model-buddy/inflight.json`, `inflight.lock` |
| SWR refresh lockfiles | `~/.local/state/model-buddy/refresh-<harness>.lock` |
| Claude statusLine shim | `~/.local/state/model-buddy/shims/claude-statusline.sh` |
| System One models & daemons | `~/.local/state/model-buddy/system-one/<model-id>/` |

---

## Development & Testing

```bash
go vet ./...
go test -race -count=1 ./...
node --check internal/ui/assets/app.js
```

### Documentation

- **[docs/spec.md](docs/spec.md)** — Authoritative engineering specification (config schema, Option C pacing math, harness adapter contracts, System One wire protocol, CLI/HTTP/MCP schemas, and verification matrix).
- **[DESIGN.md](DESIGN.md)** — Atelier Press dark-mode visual design system for the embedded 5-step Web UI.
- **[AGENTS.md](AGENTS.md)** — Contributor and AI-agent guardrails, package map, and verification commands.
- **[docs/model-buddy-plan.md](docs/model-buddy-plan.md)** — Product specification, architecture overview, and completed M0–M4 roadmap.
