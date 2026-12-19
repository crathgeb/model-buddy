# AGENTS.md — model-buddy

## Project Summary

`model-buddy` is a shipped, single-binary **Go** (`1.25+`) application providing:
- A fast CLI (`model-buddy pick`, `release`, `status`, `setup`, `record`) returning structured `(harness, model, effort)` decisions (`json`, `text`, `env`, `flags`).
- An embedded 6-step Web UI (`model-buddy ui`, served via Go `embed.FS`) styled with the **Atelier Press** dark-mode visual system for configuring harnesses, routing lanes, quota policy, classifiers, simulating decisions, and inspecting the request audit log.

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
│   ├── engine/                # Core Pick() & Simulate() pipelines, catalog drift validation, explanation builder
│   └── ui/                    # Localhost net/http API + embed.FS assets (internal/ui/assets/{index.html,app.css,app.js})
├── plugin/                    # CLI-only installable agent plugin & model-buddy skill
├── docs/
│   ├── spec.md                # Authoritative engineering specification (M1–M4 implemented)
│   └── model-buddy-plan.md    # Product specification & completed M0–M4 roadmap
├── mockups/
│   └── model-buddy-ui-mock.html  # Historical M0 interactive prototype (superseded by internal/ui/assets/)
├── DESIGN.md                  # Atelier Press Dark-Mode visual design system
└── README.md                  # User & developer guide
```

## Authoritative References

Read these before making design or implementation changes:
- **[docs/spec.md](docs/spec.md)** — Authoritative engineering specification for shipped M1–M4 behavior (config schema, Option C pacing math, live `agy`/`claude`/`codex`/`custom` adapter contracts, TypeSafe `/v1/systemone` wire protocol, CLI/HTTP schemas, and verification matrix).
- **[internal/ui/assets/](internal/ui/assets/)** — Live shipped embedded Web UI (`index.html`, `app.css`, `app.js`). *(Note: [mockups/model-buddy-ui-mock.html](mockups/model-buddy-ui-mock.html) is the historical M0 prototype; do not treat it as newer than the shipped embedded UI.)*
- **[DESIGN.md](DESIGN.md)** — Locked Atelier Press Dark-Mode visual design system for the embedded 6-step Web UI (palette, typography, spacing, and component tokens).
- **[docs/model-buddy-plan.md](docs/model-buddy-plan.md)** — Product overview, core architecture, and completed M0–M4 milestone history.

## Shipped Product Decisions & Guardrails

- **UX, functionality, and visual design are locked.** Do not alter the 6-step (`01`–`06`) stepper structure, persistent top Save bar, Master/Detail Routing Lanes editor with tag chips and vertical cascading fallback rows (`Harness → Model → Effort`), 3-preset Quota Policy cards, 3-classifier Decision Making cards, Step 5 Try It Out simulator, Step 6 Audit Log Master/Detail historical Routing Slip, or the Atelier Press visual tokens without explicit user approval.
- **Atelier Press Dark Mode only:** Light Mode and the top-bar theme toggle were removed. The shipped UI is strictly dark (`data-mode="dark"`, `#101112` obsidian canvas, `#151618` committed top shell, `#f25c2a` surgical Signal Orange).
- **Step 1 Harness panel interactions:**
  - Header uses a compact **icon-only Refresh button** (`28×28px`, spinning icon while refreshing) next to the enable/disable switch.
  - Claude Code provides **one-click telemetry shim setup & uninstall** (`POST`/`DELETE /api/harnesses/{id}/setup`) with automatic backup and upstream `statusLine` chaining.
  - When a harness has its telemetry shim installed and is awaiting its first live reading (`source == "none"`), the UI runs **automatic live telemetry polling** (`3s` interval while visible + foreground/focus recheck) with an inline `"Listening for live telemetry..."` indicator.
- **System One 3-model catalog (`internal/sysone`):**
  - Exactly 3 models: **`kev`** *(Recommended, local `jaredpalmer/kev` via `git` + `uv` / MLX)*, **`openjev`** *(Linux + NVIDIA CUDA local or remote `--endpoint`)*, and **`jev-api`** *(Hosted TypeSafe AI API, default `TYPESAFE_API_KEY`)*. `laya-onnx` has been removed.
  - Uses real installers, PID-managed detached daemons (`start.sh`, `stop.sh`, `server.pid`, `server.log`), honest health checks, and the canonical **TypeSafe `/v1/systemone` wire protocol** (`state`, `model`, `questions.lane.choice` → `answers.lane.choice`, with legacy fallback) at `timeout_ms: 6000` default.
- **Core engineering invariants:**
  - Keep everything in a single Go binary with zero external runtime requirements for core CLI, Fast Rules, and embedded UI (CLI-first; MCP server deferred).
  - Pull models, effort levels, and per-pool quota snapshots dynamically from each harness adapter rather than hardcoding static model lists.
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
