---
name: model-buddy
description: >-
  Routes coding and sub-agent tasks to the best (harness, model, effort) tuple
  using configured routing lanes and live subscription quota pacing. Use before
  spawning sub-agents, when choosing a harness, model, or effort level for a
  task, when checking live quota usage and pace across subscriptions, or when
  creating and releasing in-flight quota reservations.
---

# model-buddy

Use `model-buddy` to pick the right `(harness, model, effort)` for a task based on the user's routing lanes and live quota pressure instead of guessing a model.

## When to call `model-buddy`

- Before spawning a sub-agent or delegating a coding task.
- When deciding which harness, model, or effort level fits a task's complexity.
- When checking live weekly or 5-hour quota usage across enabled harnesses.
- When launching multiple concurrent sub-agents so each task reserves short-TTL quota headroom.

## Workflow: MCP first, CLI fallback

### 1. Prefer the MCP tools when available

When the `model-buddy` MCP server is connected, call its tools directly:

- `recommend_model` — Pass `prompt` (and optionally `lane`, `tags`, `critical`, `reserve`). Note that `reserve` defaults to `true` in MCP.
- `quota_status` — Inspect live weekly and 5-hour usage, pace level, reset times, and active in-flight count across enabled harnesses (`refresh: true` forces a live refresh).
- `list_lanes` — Inspect configured lane IDs, classification tags, and ordered fallback chains.

### 2. Fall back to the CLI when needed

Use the CLI if MCP is not connected, or when you need CLI-only filters (`--harness`, `--exclude`, `--ttl`, `--fresh`) or shell output (`--format env|flags`):

```bash
# Get a JSON decision with an in-flight reservation
model-buddy pick --prompt "Debug race condition in OAuth token refresh" --reserve --json

# Constrain by lane, tags, harness allowlist, or exclusions
model-buddy pick --lane hard --critical --json
model-buddy pick --prompt "Write unit tests" --tags tests,api --harness antigravity --exclude antigravity:claude-sonnet-5-5 --json

# Emit ready-to-pass CLI flags or shell env vars
model-buddy pick --prompt "Fix typo in README" --format flags
eval "$(model-buddy pick --prompt "Audit auth middleware" --reserve --format env)"

# Inspect live quota status
model-buddy status --json
model-buddy status --refresh --json
```

## Apply the recommendation

1. Launch the sub-agent using the returned `harness`, `model`, and `effort` (or pass `command` / `cli_flags` when shelling out to a harness CLI).
2. Respect quota-paced fallbacks:
   - Read `reason`, `skipped`, and `forced_fallback` to understand why a primary model was bypassed.
   - Do not override a fallback back to a throttled primary model unless the task genuinely requires reserved headroom, in which case re-request with `critical: true` (MCP) or `--critical` (CLI).
3. If the current runtime cannot invoke the chosen `harness`, re-run via CLI with `--harness <allowed>` or `--exclude <harness>` / `--exclude <harness:model>`.

## Release reservations promptly

Whenever `reserved` is `true` and `reservation_id` is non-empty (default in MCP `recommend_model`, or `--reserve` in CLI), release it as soon as the sub-agent finishes or fails:

```bash
model-buddy release <reservation_id>
```

Releasing promptly frees in-flight quota headroom for the next task instead of waiting for the reservation TTL to expire.

## Handle warnings and exit codes

- **Warnings (`warnings` array):** Surface actionable warnings to the user rather than ignoring them.
  - If Claude Code reports missing live telemetry (`source: "none"` or no telemetry captured yet), suggest running `model-buddy setup claude-code` or setting it up in `model-buddy ui`.
  - If a configured model drifted from a harness's discovered catalog, mention running `model-buddy status --refresh` or updating lanes in `model-buddy ui`.
- **CLI exit codes:**
  - `0` — Success.
  - `1` — Runtime or I/O error.
  - `2` — Invalid flags, unknown lane or harness, or invalid config.
  - `3` — No eligible fallback candidate (all candidates disabled, filtered out, or missing from catalog). Check `model-buddy status --json` or relax `--harness` / `--exclude` filters.

## Full reference

See [CLI and MCP Reference](./references/cli-and-mcp.md) for complete MCP input/output schemas, `PickResult` fields, CLI flags, output formats, quota pace levels, and reservation commands.
