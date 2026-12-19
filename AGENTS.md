# AGENTS.md — model-buddy

## Project Summary

`model-buddy` is a single-binary **Go** application providing:
- A fast CLI (`model-buddy pick`, `status`, `setup`, `record`) returning structured JSON `(harness, model, effort)` decisions.
- A stdio MCP server (`model-buddy mcp`) backed by the same decision engine.
- An embedded 5-step Web UI (`model-buddy ui`, served via `embed.FS`) for configuring harnesses, routing lanes, quota policy, classifiers, and testing decisions.

## Authoritative References

Read these before making design or implementation changes:
- **[docs/spec.md](docs/spec.md)** — Authoritative engineering specification for M1–M4 (config schema, Option C pacing math, live `agy`/`claude` adapter contracts, CLI/HTTP/MCP schemas, and verification matrix).
- **[docs/model-buddy-plan.md](docs/model-buddy-plan.md)** — Locked product specification, Go package layout, core interfaces (`HarnessAdapter`, `Classifier`), CLI JSON contract, storage paths, and milestones (`M0`–`M4`).
- **[mockups/model-buddy-ui-mock.html](mockups/model-buddy-ui-mock.html)** — Locked interactive functional, UX, and Atelier Press visual reference for the 5-step Web UI.
- **[DESIGN.md](DESIGN.md)** — Locked Atelier Press visual design system for the embedded 5-step Web UI (dark-first & light mode palette, typography, spacing, and component tokens).

## Current Phase & Guardrails

- **UX, functionality, and visual design are locked.** Do not alter the 5-step wizard structure, persistent top Save bar, Master/Detail Routing Lanes editor with tag chips and vertical cascading fallback rows (`Harness → Model → Effort`), 3-preset Quota Policy cards, 3-classifier Decision Making cards (with System One installable model list), Step 5 Try It Out simulator, or the Atelier Press visual tokens without explicit user approval.
- **M0 (Atelier Press visual reskin & `DESIGN.md`) is complete.** **Next milestone is M1 (Go Core Engine, Adapters & CLI).**
- **M1+ Implementation Rules:**
  - Keep everything in a single Go binary with zero external runtime requirements for core CLI + Fast Rules + embedded UI.
  - Pull models, effort levels, and per-pool quota snapshots dynamically from each harness adapter rather than hardcoding static model lists.
  - Treat Routing Lane classification tags as the single source of truth across Fast Rules, System One, and Harness LLM classifiers.
  - Ensure non-deterministic classifiers (System One, Harness LLM) always degrade cleanly to Fast Rules on timeout or unavailability.
  - Follow standard paths: config at `~/.config/model-buddy/config.yaml`, cache/state at `~/.local/state/model-buddy/`.
