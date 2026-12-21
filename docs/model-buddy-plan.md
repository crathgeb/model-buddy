# model-buddy — Product Specification & Architecture Plan

> **Status:** **Complete (M0–M4 shipped)** — single-binary Go application implemented and verified.  
> **Authoritative Engineering Spec:** [docs/spec.md](spec.md)  
> **Shipped Embedded Web UI:** [internal/ui/assets/](../internal/ui/assets/) (`index.html`, `app.css`, `app.js`) styled with **Atelier Press Dark Mode** ([DESIGN.md](../DESIGN.md)). *(Historical M0 interactive prototype: [mockups/model-buddy-ui-mock.html](../mockups/model-buddy-ui-mock.html).)*  
> **Project Repo:** `~/dev/crathgeb/model-buddy` (Go `1.25+`)

---

## 1. Concept & Goals

**model-buddy** is a fast, local, single-binary **Go** tool that orchestrating AI agents and deterministic scripts call before spawning a sub-agent to decide the best **`(harness, model, effort)`** tuple for the task.

It solves two problems at once:
1. **Task-to-model routing:** Matching what a sub-agent needs to accomplish to the right capability tier (harness, model, and reasoning/effort level).
2. **Subscription quota pacing:** Actively tracking each harness's live usage pools (e.g., 5-hour burst windows and 7-day weekly caps) and shifting work to backups when a subscription is burning ahead of pace—while reserving remaining headroom for critical work.

### Core Principles
- **Simple to configure, smart under the hood:** Users configure harnesses, tagged routing lanes with ordered fallbacks, and one high-level quota style via an embedded Web UI—no complex matrices or math sliders on the main screen.
- **Dynamic, not hardcoded:** Available models, supported effort levels, and quota pools are pulled from each harness rather than statically maintained.
- **Fast & callable everywhere:** Instant Go CLI returning structured JSON (`json`, `text`, `env`, `flags`) for deterministic scripts, harnesses, and CLI-first coding agent skills.
- **Pluggable classification:** Supports pure deterministic rules (`~1ms`), local/hosted **System One** decision models (`~110–180ms`), or a **Harness LLM** (`~1–2s`), all driven by the same lane tags and guaranteed to degrade cleanly to Fast Rules.

---

## 2. Shipped Functional & UX Design (Embedded Web UI)

The live shipped Web UI in [internal/ui/assets/](../internal/ui/assets/) (served via Go `embed.FS` by `model-buddy ui`) implements the locked 5-step wizard using **Atelier Press Dark Mode only** (`data-mode="dark"`; Light Mode and the top-bar theme toggle were removed to keep the interface focused).

### Shell & Navigation
- **Persistent committed dark top bar:** Signal Orange brand mark and title on the left; unsaved-changes indicator + **Save Configuration** button always visible on the right (writes `~/.config/model-buddy/config.yaml` via `PUT /api/config`).
- **5-step focused wizard navigation:** Segmented `01`–`05` step rail at the top *and* `Back` / `Next` footer controls so only one section is shown at a time:
  1. **Harnesses**
  2. **Routing Lanes**
  3. **Quota Policy**
  4. **Decision Making**
  5. **Try It Out**

### Step 1 — Harnesses
- Toggle each harness ON/OFF (built-in: **Claude Code**, **Antigravity**, **Codex CLI**; plus user-defined `type: "custom"` shell adapters).
- **Compact header icon-only Refresh button (`28×28px`):** Positioned next to the enable/disable switch in each harness header, spinning while querying live models and quota (`POST /api/harnesses/{id}/refresh`):
  - **Antigravity (`agy`):** Pulls live models & effort levels via `agy models` and per-pool quota via `agy usage --json`.
  - **Claude Code (`claude`):** Reads aliases, models and effort levels from the model catalog Claude Code saves for the signed-in account, plus models seen in `~/.claude/settings.json` and telemetry.
  - **Codex CLI (`codex`):** Pulls live models, effort levels and rate limits from `codex app-server`, with `~/.codex/sessions/**/*.jsonl` as fallback.
- **One-click Claude Code telemetry setup & automatic live polling:**
  - Inline **Set up telemetry** / **Uninstall shim** controls (`POST` / `DELETE /api/harnesses/claude-code/setup`) non-destructively chain model-buddy's statusLine shim in `~/.claude/settings.json` with automatic backup.
  - Once installed and awaiting its first live reading (`source == "none"`), the UI displays an inline `"Listening for live telemetry..."` indicator and automatically polls `/api/harnesses` + `/api/quota` every `3s` (pausing when hidden, rechecking immediately on tab focus/visibility) until live quota arrives.
- **Per-pool quota meters:** Displays weekly usage bar with an elapsed-time marker, reset countdown, status label, active in-flight count, and 5-hour burst percentage. Harnesses with multiple model-group pools (e.g., Antigravity's **Gemini Models Pool** vs. **3rd-Party (Claude) Pool**) show each pool separately.

### Step 2 — Routing Lanes (Master / Detail)
- **Master pane (left):** List of lanes showing name, tag count, and fallback count, plus inline **+ Add Custom Lane** form (no browser prompt dialogs).
  - Default lanes: **Hard / Deep Work**, **Everyday Coding**, **Quick & Light**.
- **Detail pane (right):** Focused editor for the selected lane:
  - Inline-editable lane name (and Delete action for custom lanes).
  - **Classification Tags:** Editable chip input (type keyword + `Enter` to add, remove button to delete). These tags are the **single source of truth** across all three classifiers.
  - **Vertical Fallback Order (Drag-and-Drop + Keyboard Up/Down):** Vertically stacked rows (`1st`, `2nd`, `3rd`, ...) with drag handles and keyboard move buttons to reorder top-to-bottom. Each row cascades cleanly:
    `Harness` → `Model (pulled from that harness)` → `Effort (supported by that model)` → `Move Up / Move Down / Remove`
    with a `+ Add fallback option` button below.

### Step 3 — Quota Policy
Three plain-English policy cards (pick one; no raw pacing math sliders in the main UI):
- **Spread Load:** Shift non-critical work to backups as soon as a pool burns faster than its weekly pace.
- **Smart Pace *(Recommended)*:** Use #1 freely while on pace; when a pool runs hot (ahead of pace & above reserve threshold, ≥75% with substantial time remaining), shift normal/low work to #2 and reserve the remaining buffer for **Critical** tasks.
- **Quality First:** Stick with #1 until the pool is nearly maxed out (~90%) or hits a 5-hour burst cap.

Handled automatically under the hood:
- **Per-pool tracking** (never conflates separate quota pools within a harness).
- **5-hour burst protection** (hard-blocks at ≥90% burst even if weekly usage is low).
- **Use-it-or-lose-it** (does not needlessly hold back a pool that resets within 24h and is on/under pace).
- **In-flight sub-agent smoothing** (`flock`-protected short-TTL reservation counter so parallel spawns don't stampede a single pool between quota refreshes).

### Step 4 — Decision Making (Task Classification)
Three selectable classifier cards with consistent `~latency · cost` badges:
1. **Fast Rules** (`~1ms · $0`) — Pure Go matching against caller flags + Lane Tags. Shows the live tag index built from Step 2.
2. **System One** (`~80ms · $0` badge; `~110–180ms` across models) — Non-autoregressive probabilistic decision model speaking the canonical **TypeSafe `/v1/systemone`** wire protocol (`timeout_ms: 6000` default).
   - Displays the 3-model catalog with live health status (`Running` / `Installed · Stopped` / `Needs API Key`) and one-click **Install / Configure API / Start / Start & Use / Use This / Remove** controls (`laya-onnx` was removed):
     - **Kev (Qwen3.5 System One)** — `jaredpalmer/kev · Local Qwen3.5 (uv / MLX)` (`~1.6 GB`, `~180ms · $0`, PID-managed local daemon on `127.0.0.1:8009`) *[Recommended]*
     - **OpenJev** — `ejhshen/OpenJev · CUDA Python (Qwen3.5-4B)` (`~8 GB`, `~110ms · $0`, Linux + NVIDIA CUDA local daemon or remote `--endpoint`)
     - **Hosted Jev API (TypeSafe AI)** — `TypeSafe AI · Hosted /v1/systemone API` (`0 MB`, `~150ms · API $`, `TYPESAFE_API_KEY` env var)
   - Automatically falls back to **Fast Rules** if unconfigured, stopped, unreachable, or timed out.
3. **Harness LLM** (`~1-2s · quota`) — Calls a fast model chosen from Step 1's discovered models (`agy -p` or `claude -p`). Automatically falls back to **Fast Rules** if unavailable.

### Step 5 — Try It Out
- Free-text task prompt input + clickable sample prompts.
- Simulated per-pool quota detent sliders (`Claude Code`, `Antigravity · Gemini Pool`, `Antigravity · Claude Pool`) + quick scenario presets (*Normal day*, *Claude Code 80% · 3.5d left*, *Claude Code 80% · resets tonight*, *Claude Code 5h burst full (92%)*) + **Mark task as Critical** checkbox.
- Live two-column **Routing Slip** powered by `POST /api/simulate` (pure in-memory, zero side effects on `inflight.json`) showing classifier used → matched lane & tags → recommended `(Harness · Model · Effort)` → rationale & skipped-fallback trace alongside a monospace telemetry strip.
- Collapsible "Peek under the hood" preview of `model-buddy pick --json` and generated `config.yaml`.

---

## 3. Technical Architecture (Go)

### Single Binary Surfaces
```text
model-buddy pick [--lane <id>] [--prompt <str|->] [--tags a,b] [--harness <id>] [--exclude <h[:m]>] [--critical] [--reserve] [--ttl <dur>] [--fresh] [--format json|text|env|flags] [--json] [--config <path>]
model-buddy release <reservation_id> [--json]      # Idempotently release an in-flight reservation early
model-buddy status [--refresh] [--json]            # Live harness & per-pool quota/pace view + drift warnings
model-buddy ui [--port 4317] [--host 127.0.0.1] [--no-open]   # Embedded Atelier Press dark-mode 5-step Web UI
model-buddy setup claude-code [--uninstall]        # Non-destructive Claude statusLine telemetry shim
model-buddy setup antigravity                      # Verifies `agy` CLI & caches initial models/usage
model-buddy setup system-one <kev|openjev|jev-api> [--remove | --start] [--api-key-env <ENV>] [--endpoint <url>]
model-buddy record --harness <id> --pool <id> [--ttl 10m] [--json]
```

### Go Package Layout
```text
~/dev/crathgeb/model-buddy/
├── cmd/model-buddy/         # CLI entrypoint & subcommands
├── internal/
│   ├── config/              # YAML load/save, defaults, validation (~/.config/model-buddy/config.yaml)
│   ├── store/               # XDG paths, atomic JSON/file IO, flock-based in-flight TTL store
│   ├── harness/             # HarnessAdapter interface + claude_code, antigravity, codex, custom shell adapter
│   ├── quota/               # Option C pacing evaluator, PoolState calculation, stale-data fail-open policy
│   ├── classifier/          # Classifier interface: deterministic, system_one (/v1/systemone), harness_llm
│   ├── sysone/              # System One 3-model registry (kev, openjev, jev-api), real installers, PID daemons, health checks
│   ├── engine/              # Core Pick() & Simulate() pipelines, catalog drift validation, explanation builder
│   └── ui/                  # Localhost net/http API + embed.FS Atelier Press dark-mode assets (internal/ui/assets/)
├── plugin/                  # CLI-only installable agent plugin & model-buddy skill
├── docs/
│   ├── spec.md              # Authoritative engineering specification
│   └── model-buddy-plan.md  # This product specification & milestone summary
├── DESIGN.md                # Atelier Press Dark-Mode visual design system
├── AGENTS.md                # Contributor & agent guardrails
├── go.mod
└── README.md
```

### Core Interfaces
- **`HarnessAdapter`**
  - `ID() string`, `DisplayName() string`, `Binary() string`, `SourceLabel() string`, `DiscoveryCmd() string`
  - `DiscoverModels(ctx) ([]ModelSpec, []PoolMeta, error)` — returns model IDs, display labels, quota pool IDs, supported effort levels, and optional `RawModelIDs`.
  - `FetchQuota(ctx) ([]PoolSnapshot, error)` — returns per-pool 5h & 7d usage percentages, reset timestamps, source, and staleness (adapters may also implement `SWRQuotaAdapter`).
  - `FormatCLIArgs(model, effort string, catalog []ModelSpec) []string` — returns ready-to-use harness CLI flags.
- **`Classifier`**
  - `Classify(ctx, req ClassifyRequest, lanes []config.Lane, defaultLane string) (ClassifyResult, error)`
  - Implementations: `FastRulesClassifier`, `SystemOneClassifier` (TypeSafe `/v1/systemone` HTTP + local runner support), `HarnessLLMClassifier`. Non-deterministic classifiers always degrade cleanly to `FastRulesClassifier` on error or timeout.

### Usage Data Sources (Shipped)
| Harness | Model Discovery | Quota Source |
|---|---|---|
| **Antigravity (`agy`)** | `agy models` | `agy usage --json` (60s fresh / 30m SWR cache with `flock`-deduplicated background refresh; split by `agy-gemini` and `agy-claude` pools) |
| **Claude Code (`claude`)** | Claude Code's saved model catalog (`~/.claude/cache/model-catalog/`) + models seen in `~/.claude/settings.json` & telemetry + `extra_models` | Non-destructive statusLine shim installed via `model-buddy setup claude-code` or Step 1 UI (preserves & chains existing `statusLine.command`; writes `usage/claude-code.json`) |
| **Codex CLI (`codex`)** | `codex app-server` `model/list` (observed `~/.codex/sessions/` models if it fails) + `extra_models` | Recent `~/.codex/sessions/**/*.jsonl` `rate_limits` entries (`primary`/5h + `secondary`/7d) |
| **Custom Shell (`type: custom`)** | `discover_cmd` returning JSON catalog + `extra_models` | `usage_cmd` returning JSON pool usage (60s fresh cache, fail-open on error) |

### Storage Locations
- **Config:** `~/.config/model-buddy/config.yaml`
- **State / Cache:** `~/.local/state/model-buddy/`
  - `usage/<harness>.json` — cached quota snapshots
  - `models/<harness>.json` — cached discovered model catalogs
  - `inflight.json` & `inflight.lock` — `flock`-protected short-TTL in-flight dispatch reservations
  - `refresh-<harness>.lock` — SWR background refresh deduplication locks
  - `shims/claude-statusline.sh` — non-destructive Claude Code telemetry wrapper
  - `system-one/<model-id>/` — managed System One repos, venvs, scripts, PID/log files, and manifests

See [docs/spec.md](spec.md) for full CLI JSON output, HTTP API, and `config.yaml` schemas.

---

## 4. Phased Delivery Milestones (All Complete)

- **M0 — Visual Reskin & Design System *(Complete)***
  - Established the **Atelier Press** industrial-spec visual design system in [DESIGN.md](../DESIGN.md) and validated the 5-step UX in [mockups/model-buddy-ui-mock.html](../mockups/model-buddy-ui-mock.html). Subsequently finalized the shipped UI as **Dark Mode only** in `internal/ui/assets/`.
- **M1 — Go Core Engine, Adapters & CLI (`pick`, `release`, `status`, `setup`, `record`) *(Complete)***
  - Implemented `config.yaml` schema/validation, `antigravity` adapter (`agy models` + `agy usage --json` + SWR caching), `claude-code` adapter (non-destructive statusLine shim + `IsStatuslineInstalled()` + aliases/telemetry), per-pool Option C pacing engine + `flock`-protected in-flight TTL store, live-catalog drift validation, `Fast Rules` classifier, and full race-tested unit/CLI suites.
- **M2 — Embedded Web UI (`model-buddy ui`) *(Complete)***
  - Implemented localhost HTTP API (`/api/config`, `/api/harnesses`, `/api/harnesses/{id}/refresh`, `/api/harnesses/{id}/setup`, `/api/quota`, `/api/simulate`, plus `/api/system-one/*`) with CSRF Origin guard and embedded the Atelier Press dark-mode 5-step UI (`internal/ui/assets/`) via `embed.FS`—including Step 1 icon-only header refresh, one-click Claude Code telemetry setup/uninstall, and automatic live telemetry polling.
- **M3 — System One & Harness LLM Classifiers *(Complete)***
  - Implemented the canonical TypeSafe `/v1/systemone` client (`timeout_ms: 6000` default, with legacy fallback), `internal/sysone` 3-model catalog (`kev` Recommended, `openjev`, `jev-api`; `laya-onnx` removed) with real installers, PID-managed daemons, and honest health checks, `model-buddy setup system-one` + Step 4 UI controls, `HarnessLLMClassifier`, and automatic fallback to Fast Rules.
- **M4 — Extensibility & CLI-First Agent Packaging *(Complete)***
  - Added the built-in `codex` harness adapter (`~/.codex/sessions/` JSONL `rate_limits` parser) and generic `type: "custom"` shell harness adapter.
  - Packaged the CLI-first agent plugin and skill (`plugin/`, `.claude-plugin/marketplace.json`) for Antigravity, Claude Code, and Codex. *(The earlier `model-buddy mcp` stdio server was removed/deferred in favor of CLI-first integration and a minimal dependency footprint.)*
