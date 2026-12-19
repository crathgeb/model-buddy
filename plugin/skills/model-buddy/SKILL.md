---
name: model-buddy
description: >-
  Routes coding and sub-agent tasks to the best (harness, model, effort) tuple
  using configured routing lanes and live subscription quota pacing via the
  model-buddy CLI. Use before spawning sub-agents, when choosing a harness,
  model, or effort level for a task, when checking live quota usage and pace
  across subscriptions, or when creating and releasing in-flight quota
  reservations.
---

# model-buddy

Use the `model-buddy` CLI to pick the right `(harness, model, effort)` for a task based on the user's routing lanes and live subscription quota pressure instead of guessing a model.

## When to call `model-buddy`

- Before spawning a sub-agent or delegating a coding task.
- When deciding which harness, model, or effort level fits a task's complexity.
- When checking live weekly or 5-hour quota usage across enabled harnesses.
- When launching multiple concurrent sub-agents so each task reserves short-TTL quota headroom.

## CLI workflow

### 1. Pick a model for the task

Run `model-buddy pick` with `--prompt`, `--reserve`, and `--json` to get a structured routing decision and hold short-TTL quota headroom while the sub-agent runs:

```bash
# Get a JSON decision with an in-flight reservation
model-buddy pick --prompt "Debug race condition in OAuth token refresh" --reserve --json

# Read a long prompt from stdin (capped at 64 KiB)
printf '%s' "$TASK_PROMPT" | model-buddy pick --prompt - --reserve --json

# Override the lane, mark a task critical, or pass explicit tags
model-buddy pick --lane hard --critical --reserve --json
model-buddy pick --prompt "Write unit tests" --tags tests,api --reserve --json

# Restrict to allowed harnesses or exclude specific harnesses / harness:model pairs
model-buddy pick --prompt "Refactor auth handler" --harness antigravity --exclude antigravity:claude-sonnet-5-5 --reserve --json

# Emit ready-to-pass CLI flags or shell env vars for scripts
model-buddy pick --prompt "Fix typo in README" --format flags
eval "$(model-buddy pick --prompt "Audit auth middleware" --reserve --format env)"
```

### 2. Inspect live quota status when needed

Check weekly usage, 5-hour burst usage, pace levels, reset times, active in-flight reservations, and drift warnings across enabled harnesses:

```bash
model-buddy status --json
model-buddy status --refresh --json
```

### 3. Apply the recommendation

1. Launch the sub-agent using the returned `harness`, `model`, and `effort` (or execute the pre-built `command` / `cli_flags` when shelling out to a harness CLI).
2. Respect quota-paced fallbacks:
   - Read `reason`, `skipped`, and `forced_fallback` to understand why a primary model was bypassed.
   - Do not override a fallback back to a throttled primary model unless the task genuinely requires reserved headroom, in which case re-run with `--critical`.
3. If the current runtime cannot invoke the chosen `harness`, re-run with `--harness <allowed>` or `--exclude <harness>` / `--exclude <harness:model>`.

### 4. Release reservations promptly

Whenever `reserved` is `true` and `reservation_id` is non-empty, release the reservation as soon as the sub-agent finishes or fails:

```bash
model-buddy release <reservation_id>
```

Releasing promptly frees in-flight quota headroom for the next task instead of waiting for the reservation TTL to expire. `model-buddy release` is idempotent if the reservation already expired or was released.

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

See [CLI Reference](./references/cli-reference.md) for complete CLI flags, `PickResult` JSON fields, output formats, quota pace levels, reservation commands, and exit codes.
