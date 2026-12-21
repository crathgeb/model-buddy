# AGENTS.md — model-buddy

## Project Summary

`model-buddy` is a shipped, single-binary **Go** (`1.25+`) application providing:
- A fast CLI (`model-buddy pick`, `release`, `status`, `setup`, `record`) returning structured `(harness, model, effort)` decisions (`json`, `text`, `env`, `flags`).
- An embedded Web UI (`model-buddy ui`, served via Go `embed.FS`) styled with the **Quiet Utility** design system (left navigation, Stone Light + Soft Graphite Dark themes, slide-out mobile drawer) for configuring harnesses, routing lanes, quota policy, classification, simulating decisions in an embedded terminal, and inspecting the request audit log.

**Status:** Milestones **M0–M4 are complete** and shipped as a single binary.

## Package Layout

```text
├── cmd/model-buddy/           # CLI entrypoint, subcommands (pick, release, status, ui, setup, record, _refresh, _shim)
├── internal/
│   ├── config/                # YAML schema, defaults, validation, atomic save (~/.config/model-buddy/config.yaml)
│   ├── store/                 # XDG paths, atomic JSON/file IO, flock-based inflight TTL & audit.jsonl stores
│   ├── harness/               # HarnessAdapter interface, registry, antigravity, claude_code, codex, custom shell adapter
│   ├── quota/                 # Option C pacing evaluator, PoolState calculation, stale-data fail-open policy
│   ├── classifier/            # Classifier interface: fast_rules, system_one (/v1/systemone), harness_llm
│   ├── sysone/                # System One 3-model registry (kev, openjev, jev-api), real installers, PID daemons, health checks
│   ├── engine/                # Core Pick() & Simulate() pipelines, starting lanes, catalog drift validation, explanation builder
│   ├── guard/                 # Test-only: fails if shipped source names a model
│   └── ui/                    # Localhost net/http API + embed.FS assets (internal/ui/assets/{index.html,app.css,app.js})
├── plugin/                    # CLI-only installable agent plugin & model-buddy skill
├── docs/
│   ├── spec.md                # Authoritative engineering specification (M1–M4 implemented)
│   └── model-buddy-plan.md    # Product specification & completed M0–M4 roadmap
├── mockups/
│   └── model-buddy-ui-mock.html  # Historical M0 interactive prototype (superseded by internal/ui/assets/)
├── DESIGN.md                  # Quiet Utility visual design system (Stone Light + Soft Dark)
└── README.md                  # User & developer guide
```

## Authoritative References

Read these before making design or implementation changes:
- **[docs/spec.md](docs/spec.md)** — Authoritative engineering specification for shipped M1–M4 behavior (config schema, Option C pacing math, live `agy`/`claude`/`codex`/`custom` adapter contracts, TypeSafe `/v1/systemone` wire protocol, CLI/HTTP schemas, and verification matrix).
- **[internal/ui/assets/](internal/ui/assets/)** — Live shipped embedded Web UI (`index.html`, `app.css`, `app.js`). *(Note: [mockups/model-buddy-ui-mock.html](mockups/model-buddy-ui-mock.html) is the historical M0 prototype; do not treat it as newer than the shipped embedded UI.)*
- **[DESIGN.md](DESIGN.md)** — Locked Quiet Utility visual design system for the embedded Web UI (Stone Light & Soft Graphite Dark tokens, left navigation + mobile drawer, progressive disclosure guides, embedded terminal, and Audit Log data table + push-over inspector).
- **[docs/model-buddy-plan.md](docs/model-buddy-plan.md)** — Product overview, core architecture, and completed M0–M4 milestone history.

## Shipped Product Decisions & Guardrails

- **UX, functionality, and visual design are locked to Quiet Utility.** Do not alter the left navigation structure (`Configure`: Harnesses, Routing Lanes, Quota Policy, Classification; `Inspect & Test`: Try It Out, Audit Log), responsive slide-out mobile drawer (`≤ 960px`), contextual floating Save bar, Stone Light (`data-theme="light"`) + Soft Graphite Dark (`data-theme="dark"`) themes, bottom-anchored Harness card footers, Master/Detail Routing Lanes editor with editable `lane.description` and progressive disclosure flow diagram, stacked Quota Policy & Classification radio cards with integrated drawers, Try It Out embedded terminal, or full-width Audit Log data table + push-over right inspector without explicit user approval.
- **Harnesses page interactions:**
  - Includes a header `Refresh all` button plus a compact per-card **icon-only Refresh button** (spinning icon while refreshing) next to the enable/disable switch.
  - Bottom-anchored `.harness-bottom` keeps the collapsible `N models discovered` drawer and telemetry controls pinned to the bottom of every card.
  - Claude Code provides **one-click telemetry shim setup & uninstall** (`POST`/`DELETE /api/harnesses/{id}/setup`) with automatic backup and upstream `statusLine` chaining.
  - When a harness has its telemetry shim installed and is awaiting its first live reading (`source == "none"`), the UI runs **automatic live telemetry polling** (`3s` interval while visible + foreground/focus recheck) with an inline `"Listening for live telemetry..."` indicator.
- **System One 3-model catalog (`internal/sysone`):**
  - Exactly 3 models: **`kev`** *(Recommended, local `jaredpalmer/kev` via `git` + `uv` / MLX)*, **`openjev`** *(Linux + NVIDIA CUDA local or remote `--endpoint`)*, and **`jev-api`** *(Hosted TypeSafe AI API, default `TYPESAFE_API_KEY`)*. `laya-onnx` has been removed.
  - Uses real installers, PID-managed detached daemons (`start.sh`, `stop.sh`, `server.pid`, `server.log`), honest health checks, and the canonical **TypeSafe `/v1/systemone` wire protocol** (`state`, `model`, `questions.lane.choice` → `answers.lane.choice`, with legacy fallback) at `timeout_ms: 6000` default.
- **Core engineering invariants:**
  - Keep everything in a single Go binary with zero external runtime requirements for core CLI, Fast Rules, and embedded UI (CLI-first; MCP server deferred).
  - **Never hardcode models.** No model IDs, aliases (including Claude's), effort lists, or rankings in shipped source, not even as a fallback. Models change regularly, so they come only from live discovery, observed usage, or the user's own config. Do not infer effort levels from model names; unknown stays unknown. When discovery fails, show saved real models marked stale or an empty state, with a warning. `internal/guard` enforces this; do not add exceptions to it. Details: docs/spec.md §3.3 and §4.6. Test fixtures and the static mockup may name models.
  - Get models through `harness.ResolveCatalog`, and per-pool quota snapshots from each harness adapter.
  - Treat Routing Lane classification tags as the single source of truth across Fast Rules, System One, and Harness LLM classifiers.
  - Ensure non-deterministic classifiers (System One, Harness LLM) always degrade cleanly to Fast Rules on timeout, malformed output, or unavailability.
  - Follow XDG-compliant paths: config at `~/.config/model-buddy/config.yaml`, cache/state at `~/.local/state/model-buddy/` (atomic write-fsync-rename, `flock`-protected in-flight reservations and bounded `audit.jsonl` request audit log; `Simulate()` never writes to `audit.jsonl`).

## Standard Verification Commands

Run after code or UI changes:

```bash
go vet ./...
go test -race -count=1 ./...
node --check internal/ui/assets/app.js
```
