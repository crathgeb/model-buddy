# model-buddy — Product Specification & Architecture Plan

> **Status:** Concept, architecture, and functional UX **locked**. Visual branding and design system are intentionally **open** for a dedicated reskinning pass before UI implementation.  
> **Project Repo:** `~/dev/crathgeb/model-buddy` (Go)  
> **Interactive UX Reference Mockup:** [model-buddy-ui-mock.html](../mockups/model-buddy-ui-mock.html)

---

## 1. Concept & Goals

**model-buddy** is a fast, local, single-binary **Go** tool that orchestrating AI agents and deterministic scripts call before spawning a sub-agent to decide the best **`(harness, model, effort)`** tuple for the task.

It solves two problems at once:
1. **Task-to-model routing:** Matching what a sub-agent needs to accomplish to the right capability tier (harness, model, and reasoning/effort level).
2. **Subscription quota pacing:** Actively tracking each harness's live usage pools (e.g., 5-hour burst windows and 7-day weekly caps) and shifting work to backups when a subscription is burning ahead of pace—while reserving remaining headroom for critical work.

### Core Principles
- **Simple to configure, smart under the hood:** Users configure harnesses, tagged routing lanes with ordered fallbacks, and one high-level quota style via an embedded Web UI—no complex matrices or math sliders on the main screen.
- **Dynamic, not hardcoded:** Available models, supported effort levels, and quota pools are pulled from each harness rather than statically maintained.
- **Fast & callable everywhere:** Instant Go CLI returning structured JSON for deterministic scripts/harnesses, plus a stdio MCP server wrapping the same decision engine.
- **Pluggable classification:** Supports pure deterministic rules (`~1ms`), local/hosted **System One** decision models (`~80ms`), or a **Harness LLM** (`~1-2s`), all driven by the same lane tags.

---

## 2. Locked Functional & UX Design (Web UI)

The interactive prototype in [model-buddy-ui-mock.html](../mockups/model-buddy-ui-mock.html) is the authoritative functional and UX reference.

### Shell & Navigation
- **Persistent top bar:** Brand/title on the left; unsaved-changes indicator + **Save Configuration** button always visible on the right (writes `~/.config/model-buddy/config.yaml`).
- **5-step focused wizard navigation:** Clickable step tabs at the top *and* `← Back` / `Next →` footer controls so only one section is shown at a time:
  1. **Harnesses**
  2. **Routing Lanes**
  3. **Quota Policy**
  4. **Decision Making**
  5. **Try It Out**

### Step 1 — Harnesses
- Toggle each harness ON/OFF (v1: **Claude Code**, **Antigravity**; next: **Codex CLI**, custom shell adapters).
- **Dynamic model & effort discovery** with a **↻ Refresh** button per harness:
  - **Antigravity (`agy`):** Pulls live models & effort levels via `agy models` / `agy usage --json` (e.g., `Gemini 4 Neon`, `Gemini 4 Carbon`, `Gemini Helium`, `Gemini 4 Hydrogen`, `Orchestrator`, `Claude Opus 5.5`, `Claude Sonnet 5.5`; efforts `low`, `medium`, `high`, `xhigh`).
  - **Claude Code (`claude`):** Uses stable aliases (`opus`, `sonnet`, `haiku` + supported effort levels) augmented with models observed in local `~/.claude/` telemetry/statusline cache (plus optional manual entries).
- **Per-pool quota meters:** Displays weekly usage bar with an elapsed-time marker, reset countdown, status label, and 5-hour burst percentage. Harnesses with multiple model-group pools (e.g., Antigravity's **Gemini Models Pool** vs. **3rd-Party Claude Pool**) show each pool separately.

### Step 2 — Routing Lanes (Master / Detail)
- **Master pane (left):** List of lanes showing name, tag count, and fallback count, plus **+ Add Custom Lane**.
  - Default lanes: **Hard / Deep Work**, **Everyday Coding**, **Quick & Light**.
- **Detail pane (right):** Focused editor for the selected lane:
  - Inline-editable lane name (and Delete action for custom lanes).
  - **Classification Tags:** Editable chip input (type keyword + `Enter` to add, `×` to remove). These tags are the **single source of truth** across all three classifiers (keyword signals for Fast Rules, rubric/options for System One, prompt context for Harness LLM).
  - **Vertical Fallback Order (Drag-and-Drop):** Vertically stacked rows (`1st`, `2nd`, `3rd`, ...) with `⋮⋮` drag handles to reorder top-to-bottom. Each row cascades cleanly:
    `Harness` → `Model (pulled from that harness)` → `Effort (supported by that model)` → `Remove (×)`
    with a `+ Add fallback option` button below.

### Step 3 — Quota Policy
Three plain-English policy cards (pick one; no raw pacing math sliders in the main UI):
- **Spread Load:** Shift non-critical work to backups as soon as a pool burns faster than its weekly pace.
- **Smart Pace *(Recommended)*:** Use #1 freely while on pace; when a pool runs hot (ahead of pace & above reserve threshold, e.g., ≥75–80% with substantial time remaining), shift normal/low work to #2 and reserve the remaining buffer for **Critical** tasks.
- **Quality First:** Stick with #1 until the pool is nearly maxed out (~90%) or hits a 5-hour burst cap.

Handled automatically under the hood:
- **Per-pool tracking** (never conflates separate quota pools within a harness).
- **5-hour burst protection** (hard-blocks or steps down if short-term burst nears cap).
- **Use-it-or-lose-it** (does not needlessly hold back a pool that resets imminently and is on/under pace).
- **In-flight sub-agent smoothing** (short-TTL reservation counter so parallel spawns don't stampede a single pool between quota refreshes).

### Step 4 — Decision Making (Task Classification)
Three selectable classifier cards with consistent `~latency · cost` badges:
1. **Fast Rules** (`~1ms · $0`) — Pure Go matching against caller flags + Lane Tags. Shows the live tag index built from Step 2.
2. **System One** (`~80ms · $0`) — Non-autoregressive probabilistic decision model (`/v1/systemone` interface).
   - If none is installed, displays a selectable **installable model list** showing runtime, download size, latency/cost, and one-click **Install / Use This / Remove**:
     - **Laya (ONNX)** — `receptron/laya-onnx` (~180 MB, `~60ms · $0`, no Python) *[Recommended]*
     - **Kev (Qwen3.5 System One)** — `jaredpalmer/kev` (~450 MB, `~90ms · $0`, local `/v1/systemone` server)
     - **OpenJev** — `ejhshen/OpenJev` (~600 MB, `~110ms · $0`, cross-encoder decision weights)
     - **Hosted Jev API (TypeSafe AI / OpenRouter)** — 0 MB, `~150ms · API $`
   - Automatically falls back to **Fast Rules** if unreachable or not installed.
3. **Harness LLM** (`~1-2s · quota`) — Calls a fast model chosen from Step 1's discovered models. Automatically falls back to **Fast Rules** if unavailable.

### Step 5 — Try It Out
- Free-text task prompt input + clickable sample prompts.
- Simulated per-pool quota sliders (`Claude Code`, `Antigravity · Gemini Pool`, `Antigravity · Claude Pool`) + quick scenario presets (*Normal day*, *Claude 80% · 3.5d left*, *Claude 80% · resets tonight*, *Claude 5h burst 92%*) + **Mark task as Critical** checkbox.
- Live plain-English recommendation banner showing: classifier used → matched lane & matched tags → recommended `(Harness · Model · Effort)` → why that choice won or why earlier fallbacks were skipped.
- Collapsible "Peek under the hood" preview of `model-buddy pick --json` and `config.yaml`.

### Reskinning Handoff Notes (Next Session)
When running the reskinning skill against [model-buddy-ui-mock.html](../mockups/model-buddy-ui-mock.html):
- **Keep intact (locked):** 5-step wizard + persistent top Save bar, Step 1 live harness discovery & per-pool meters, Step 2 Master/Detail layout with tag chips and vertical drag-and-drop cascading fallback rows (`Harness → Model → Effort`), Step 3 three-preset quota cards, Step 4 three classifier cards with consistent `~latency · cost` pills and the System One installable model list, Step 5 end-to-end prompt + per-pool quota tester.
- **Open to redesign:** Brand identity/logo/wordmark, visual design system, color palette, light/dark mode, typography, spacing, surface treatment, icons, motion, and component polish.

---

## 3. Technical Architecture (Go)

### Single Binary Surfaces
```text
model-buddy pick [--lane <id>] [--prompt "..."] [--tags a,b] [--critical] [--reserve] [--json]
model-buddy status [--json]                  # Live harness & per-pool quota/pace view
model-buddy ui [--port 4317]                 # Opens embedded 5-step Web UI (embed.FS)
model-buddy mcp                              # Stdio MCP server (recommend_model, quota_status, list_lanes)
model-buddy setup claude-code                # Installs non-destructive Claude statusline cache shim
model-buddy setup antigravity                # Verifies `agy` CLI & caches initial models/usage
model-buddy setup system-one [laya|kev|...]  # Installs/manages local System One runtime & weights
model-buddy record --harness ... --pool ...  # Optional explicit in-flight reservation tracking
```

### Go Package Layout
```text
~/dev/crathgeb/model-buddy/
├── cmd/model-buddy/         # CLI entrypoint & subcommands
├── internal/
│   ├── config/              # YAML load/save, defaults, validation (~/.config/model-buddy/config.yaml)
│   ├── harness/             # HarnessAdapter interface + claude_code, antigravity (codex later)
│   ├── quota/               # Per-pool snapshot cache, Option C pacing evaluator, in-flight TTL store
│   ├── classifier/          # Classifier interface: deterministic, system_one (/v1/systemone), harness_llm
│   ├── sysone/              # System One model registry, downloader/installer, health checks
│   ├── engine/              # Core Pick() pipeline: Classify -> Walk Fallbacks -> Pace -> Reserve -> Explain
│   ├── mcp/                 # Stdio MCP server exposing engine tools
│   └── ui/                  # Go HTTP API + embed.FS static web UI assets
├── go.mod
└── README.md
```

### Core Interfaces
- **`HarnessAdapter`**
  - `ID() string`
  - `DiscoverModels(ctx) ([]ModelSpec, error)` — returns model IDs, display labels, quota pool IDs, and supported effort levels.
  - `FetchQuota(ctx) ([]PoolSnapshot, error)` — returns per-pool 5h & 7d usage percentages, reset timestamps, and snapshot freshness.
  - `FormatCLIArgs(model, effort string) []string` — returns ready-to-use harness CLI flags.
- **`Classifier`**
  - `Classify(ctx, req ClassifyRequest, lanes []Lane) (ClassifyResult, error)`
  - Implementations: `FastRulesClassifier`, `SystemOneClassifier` (`/v1/systemone` HTTP or local ONNX), `HarnessLLMClassifier`. Non-deterministic classifiers always degrade cleanly to `FastRulesClassifier` on error/timeout.

### Usage Data Sources (V1)
| Harness | Model Discovery | Quota Source |
|---|---|---|
| **Antigravity (`agy`)** | `agy models` | `agy usage --json` (cached with short TTL, e.g., 60s; split by model-group quota pool) |
| **Claude Code (`claude`)** | Stable aliases (`opus`, `sonnet`, `haiku`) + observed `~/.claude/` telemetry | Statusline cache shim installed via `model-buddy setup claude-code` (preserves any existing statusline script; writes live `rate_limits` JSON to `~/.local/state/model-buddy/usage/claude-code.json`) + `~/.claude/` JSONL fallback |

### Storage Locations
- **Config:** `~/.config/model-buddy/config.yaml`
- **State / Cache:** `~/.local/state/model-buddy/`
  - `usage/<harness>.json` — cached quota snapshots
  - `models/<harness>.json` — cached discovered model catalogs
  - `inflight.json` — short-TTL in-flight dispatch reservations
  - `system-one/` — managed local System One models & binaries

### CLI JSON Output Contract (`model-buddy pick --json`)
```json
{
  "harness": "antigravity",
  "model": "gemini-4-neon",
  "effort": "high",
  "quota_pool": "agy-gemini",
  "lane": "hard",
  "matched_tags": ["architecture", "debug"],
  "classifier": "deterministic",
  "critical": false,
  "cli_flags": ["--model", "gemini-4-neon", "--effort", "high"],
  "reason": "Stepped to fallback #2 because Claude Code Opus was skipped: quota pool is 80% used with 3.5 days left (reserved for Critical tasks).",
  "fallbacks": [
    { "harness": "antigravity", "model": "claude-opus-5.5", "effort": "high", "quota_pool": "agy-claude" }
  ]
}
```

---

## 4. Phased Delivery Milestones

- **M0 — Visual Reskin & Design System *(Next Session)***
  - Run reskinning skill on [model-buddy-ui-mock.html](../mockups/model-buddy-ui-mock.html) to lock final branding, palette, typography, and component system without altering the locked 5-step UX.
- **M1 — Go Core Engine, Adapters & CLI (`pick`, `status`, `setup`)**
  - Initialize Go module in `~/dev/crathgeb/model-buddy`.
  - Implement config schema, `antigravity` adapter (`agy models` + `agy usage --json`), `claude-code` adapter (statusline cache shim + aliases/telemetry), per-pool Option C pacing engine + in-flight TTL store, `Fast Rules` classifier, and full unit tests covering pacing edge cases (mid-week hot, critical reserve override, use-it-or-lose-it, 5h burst cap, parallel bursts).
- **M2 — Embedded Web UI (`model-buddy ui`)**
  - Implement local Go HTTP API (`/api/config`, `/api/harnesses`, `/api/harnesses/:id/refresh`, `/api/quota`, `/api/simulate`) and embed the reskinned 5-step UI via `embed.FS`.
- **M3 — System One & Harness LLM Classifiers**
  - Implement `/v1/systemone` client, `model-buddy setup system-one` + UI install/remove endpoints (Laya ONNX, Kev, OpenJev, Hosted Jev API), Harness LLM classifier, and automatic fallback to Fast Rules.
- **M4 — MCP Server & Extensibility**
  - Add `model-buddy mcp` stdio server (`recommend_model`, `quota_status`, `list_lanes`).
  - Add `codex` harness adapter (`~/.codex/sessions/` JSONL `rate_limits` reader) and generic custom shell harness adapter.
