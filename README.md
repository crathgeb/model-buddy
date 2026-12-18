# model-buddy

> **Status:** Concept, architecture, and functional UX are **locked**. Currently awaiting a dedicated visual reskinning & design system pass (**M0**) before beginning **M1** Go implementation.

**model-buddy** is a fast, local, single-binary **Go** tool that orchestrating AI agents and deterministic scripts call before spawning a sub-agent to choose the best **`(harness, model, effort)`** tuple for a task.

It combines:
1. **Task-to-model routing:** Classifies tasks into configurable routing lanes with ordered fallbacks using shared lane tags—via pure Go rules (`~1ms`), local/hosted System One decision models (`~80ms`), or a Harness LLM (`~1–2s`).
2. **Per-pool subscription quota pacing:** Tracks live usage pools per harness (weekly windows + 5-hour burst caps) and shifts non-critical work to backups when a pool runs ahead of pace while reserving headroom for critical tasks.

## Surfaces (Single Go Binary)

- **CLI (`model-buddy pick`, `status`, `setup`, `record`)** — Instant structured JSON recommendations for scripts and agent harnesses.
- **MCP Server (`model-buddy mcp`)** — Stdio MCP server exposing `recommend_model`, `quota_status`, and `list_lanes`.
- **Embedded Web UI (`model-buddy ui`)** — Local 5-step setup & simulation wizard served via `embed.FS` (writes `~/.config/model-buddy/config.yaml`).

## Planning & Reference Docs

- **Architecture & Product Plan:** [docs/model-buddy-plan.md](docs/model-buddy-plan.md)
- **Interactive UX Reference Mockup:** [mockups/model-buddy-ui-mock.html](mockups/model-buddy-ui-mock.html)

## Delivery Roadmap

- **M0 (Next):** Visual reskinning & design system pass on [mockups/model-buddy-ui-mock.html](mockups/model-buddy-ui-mock.html) (preserving locked 5-step UX).
- **M1:** Go core engine, `antigravity` & `claude-code` adapters, quota pacing engine, Fast Rules classifier, CLI (`pick`, `status`, `setup`).
- **M2:** Embedded Web UI (`model-buddy ui`) and local HTTP API.
- **M3:** System One (`/v1/systemone` + local runtime installer) and Harness LLM classifiers.
- **M4:** Stdio MCP server (`model-buddy mcp`), Codex CLI adapter, and custom shell adapters.
