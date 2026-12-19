# model-buddy CLI and MCP Reference

Detailed schemas, flags, output formats, and exit codes for `model-buddy`.

## MCP Server

Server command: `model-buddy mcp` (newline-delimited JSON-RPC 2.0 over stdio; logs on stderr).

### `recommend_model`

Selects the best `(harness, model, effort)` tuple for a task.

**Input schema:**

| Field | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `prompt` | `string` | `""` | Task description for the sub-agent |
| `lane` | `string` | `""` | Explicit lane ID (bypasses classifier) |
| `tags` | `string[]` | `[]` | Explicit task tags |
| `critical` | `boolean` | `false` | Allow consuming reserved quota headroom |
| `reserve` | `boolean` | `true` | Record a short-TTL in-flight reservation |

Returns a JSON-encoded `PickResult` (see below).

### `quota_status`

Returns live per-pool weekly and 5-hour quota usage, pace status, reset times, and active in-flight counts across enabled harnesses.

**Input schema:**

| Field | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `refresh` | `boolean` | `false` | Bypass caches and synchronously refresh models and quota |

**Output fields:** `quota_policy`, `classifier_mode`, `inflight_count`, `harnesses[]` (`id`, `name`, `enabled`, `source_label`, `model_count`, `pools[]`, `warnings[]`), `pools[]`, `warnings[]`.

Each pool in `pools[]` includes:
- `harness_id`, `pool_id`, `pool_label`
- `weekly_used_pct`, `effective_weekly_pct`, `weekly_reset_at`
- `burst_5h_pct`, `effective_burst_5h_pct`, `burst_5h_reset_at`
- `inflight_count`, `days_left`, `elapsed_frac`, `pace`
- `level` (`cool` | `hot` | `reserve` | `expiring` | `blocked`), `label`
- `source`, `fetched_at`, `stale`

### `list_lanes`

Lists configured routing lanes, classification tags, and ordered fallback chains.

**Input schema:** `{}` (no parameters).

**Output fields:** `default_lane`, `quota_policy`, `classifier_mode`, `lanes[]` (`id`, `name`, `default`, `reserve_ttl`, `tags[]`, `fallbacks[]` of `{harness, model, effort}`).

---

## `PickResult` JSON Schema

Returned by both `recommend_model` (MCP) and `model-buddy pick --json` (CLI):

```json
{
  "harness": "antigravity",
  "model": "gemini-4-neon",
  "effort": "high",
  "quota_pool": "agy-gemini",
  "lane": "hard",
  "matched_tags": ["race condition", "debug"],
  "classifier": "deterministic",
  "classifier_fallback_reason": "",
  "critical": false,
  "forced_fallback": false,
  "reserved": true,
  "reservation_id": "res_01...",
  "cli_flags": ["--model", "gemini-4-neon", "--effort", "high"],
  "command": ["agy", "--model", "gemini-4-neon", "--effort", "high"],
  "reason": "...",
  "skipped": [
    {
      "rank": 1,
      "harness": "claude-code",
      "model": "opus",
      "effort": "high",
      "quota_pool": "claude-weekly",
      "reason": "..."
    }
  ],
  "fallbacks": [
    {
      "harness": "antigravity",
      "model": "claude-opus-5-5",
      "effort": "high",
      "quota_pool": "agy-claude"
    }
  ],
  "warnings": []
}
```

Key fields to inspect:
- `harness`, `model`, `effort`: Selected target tuple.
- `command` / `cli_flags`: Pre-built CLI argv / flags for the chosen harness.
- `reserved` & `reservation_id`: If `reserved` is `true`, release `reservation_id` via `model-buddy release <reservation_id>` when the sub-agent completes.
- `forced_fallback`: `true` when every eligible pool was blocked/throttled and `model-buddy` fell back to the first eligible candidate anyway.
- `skipped`: Higher-ranked candidates skipped due to disabled harnesses, filters, catalog drift, or quota pacing.
- `warnings`: Stale/missing telemetry, classifier fallback notices, or catalog drift warnings.

---

## CLI Commands

### `model-buddy pick`

Pick a `(harness, model, effort)` for a task.

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--prompt <text\|->` | `""` | Task description; `-` reads stdin (capped at 64 KiB) |
| `--lane <id>` | `""` | Explicit routing lane ID (bypasses classifier) |
| `--tags <t1,t2>` | `""` | Comma-separated task tags (repeatable) |
| `--harness <id>` | `""` | Allowlist harness ID (repeatable) |
| `--exclude <id\|id:model>` | `""` | Exclude a harness or specific `harness:model` (repeatable) |
| `--critical` | `false` | Allow consuming reserved quota headroom |
| `--reserve` | `false` | Record a short-TTL in-flight reservation (off by default in CLI) |
| `--ttl <duration>` | lane default | Override reservation TTL (e.g. `5m`, `15m`) |
| `--fresh` | `false` | Bypass stale-while-revalidate cache and refresh quota synchronously |
| `--format <fmt>` | `text` | Output format: `json`, `text`, `env`, or `flags` |
| `--json` | `false` | Shorthand for `--format json` |
| `--config <path>` | XDG default | Path to `config.yaml` |

Default reservation TTLs by lane: `hard` (`15m`), `everyday` (`8m`), `quick` (`2m`), custom lanes (`10m` unless `reserve_ttl` is set).

#### Output formats

- `json` — Structured `PickResult` JSON object.
- `text` — Human-readable summary (`Harness`, `Model`, `Lane`, `Pool`, `Command`, `Reserve`, `Reason`, `Warning`).
- `flags` — Shell-quoted harness flags (e.g. `--model opus --effort high`).
- `env` — POSIX shell assignments suitable for `eval "$(model-buddy pick ... --format env)"`:
  - `MODEL_BUDDY_HARNESS`
  - `MODEL_BUDDY_MODEL`
  - `MODEL_BUDDY_EFFORT`
  - `MODEL_BUDDY_LANE`
  - `MODEL_BUDDY_QUOTA_POOL`
  - `MODEL_BUDDY_RESERVATION_ID`
  - `MODEL_BUDDY_CLI_FLAGS`
  - `MODEL_BUDDY_COMMAND`

### `model-buddy release <reservation_id> [--json]`

Releases an active in-flight reservation early. Idempotent if already released or expired.

### `model-buddy record --harness <id> --pool <id> [--ttl 10m] [--json]`

Manually records an in-flight reservation against a specific harness and quota pool (useful when launching work outside `pick`). Prints the reservation ID (or JSON with `reservation_id`, `harness`, `pool`, `created_at`, `expires_at`).

### `model-buddy status [--refresh] [--json] [--config <path>]`

Shows configured quota policy, classifier mode, active in-flight count, per-harness pool usage/pace, and warnings.

### `model-buddy setup`

- `model-buddy setup claude-code [--uninstall] [--json]` — Installs (or removes) the Claude Code `statusLine` telemetry shim while chaining any existing `statusLine` command and backing up `~/.claude/settings.json`.
- `model-buddy setup antigravity [--json]` — Verifies `agy` CLI discovery and usage access.
- `model-buddy setup system-one <kev|openjev|jev-api> [--remove | --start] [--api-key-env <ENV>] [--endpoint <url>] [--json]` — Installs, starts, or removes a System One classifier model.

### `model-buddy ui`

Starts the local configuration and simulator web UI (`http://127.0.0.1:4317` by default).

---

## Quota Policies & Pool Levels

- **Policies:**
  - `spread` — Shifts early when a pool runs hot (`pace > 1.15`).
  - `smart` *(default)* — Uses primary until weekly usage hits the `75%` reserve threshold or runs hot, preserving reserve for `--critical` tasks.
  - `quality` — Stays on top-ranked models up to the `90%` quality cap before falling back.
- **Pool levels:**
  - `cool` — Healthy headroom.
  - `hot` — Burning weekly quota faster than elapsed week (`pace > 1.15`).
  - `reserve` — Weekly usage at or above `75%` (held for critical tasks under `smart`).
  - `expiring` — Less than 24h left before weekly reset (favored to avoid wasting expiring quota).
  - `blocked` — Effective weekly usage `>= 95%` or 5-hour burst `>= 90%`.

---

## Exit Codes

| Code | Meaning |
| :--- | :--- |
| `0` | Success |
| `1` | Runtime or I/O error |
| `2` | Bad flags, unknown lane/harness, or invalid configuration |
| `3` | No eligible fallback candidate remained |

## Paths

- Config: `~/.config/model-buddy/config.yaml` (honors `XDG_CONFIG_HOME`)
- State & cache: `~/.local/state/model-buddy/` (honors `XDG_STATE_HOME`)
