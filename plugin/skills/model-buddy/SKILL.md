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

> **Command shape tip:** Invoke `model-buddy` directly as a standalone command with literal arguments (avoid shell wrappers like `eval "$(...)"`, command substitutions, unnecessary pipes, or shell chains like `; echo $?`, `&&`, or `||`) so host CLIs can auto-approve `Bash(model-buddy:*)` via "Always Allow" while still reporting non-zero exit codes directly.

### 1. Inspect live quota status first when you need both status and a pick

When a task needs both a quota overview and a routing decision, run `model-buddy status` **before** `model-buddy pick`. Running `status` first warms the quota cache so the subsequent `pick` reuses fresh snapshots instead of triggering a duplicate quota refresh:

```bash
model-buddy status --json
model-buddy status --refresh --json
```

### 2. Pick a model for the task

- **Launching a sub-agent:** Pass `--reserve` to hold short-TTL quota headroom while the sub-agent runs, then release the `reservation_id` when it finishes.
- **Advisory / recommendation-only / dry-run queries:** **Omit `--reserve`** when you are only answering "which model should I use?" or inspecting routing without launching a sub-agent, so you do not hold unnecessary quota headroom.

```bash
# Launch workflow: get a JSON decision with an in-flight reservation
model-buddy pick --prompt "Debug race condition in OAuth token refresh" --reserve --json

# Advisory / dry-run query (no sub-agent launched): omit --reserve
model-buddy pick --prompt "Refactor auth handler" --json

# Omit --lane by default so the classifier routes the task.
# To override, use a lane ID from `model-buddy status --json` (`lanes[].id`);
# lanes are user-customizable, so never assume specific IDs exist.
model-buddy pick --lane <lane-id> --critical --reserve --json
model-buddy pick --prompt "Write unit tests" --tags tests,api --reserve --json

# Restrict to allowed harnesses or exclude specific harnesses / harness:model pairs
model-buddy pick --prompt "Refactor auth handler" --harness antigravity --exclude "antigravity:<model-id>" --reserve --json

# Emit ready-to-pass CLI flags
model-buddy pick --prompt "Fix typo in README" --format flags
```

For very long prompts (capped at 64 KiB), `--prompt -` reads from stdin. For shell scripts that need POSIX assignments, `--format env` outputs `MODEL_BUDDY_*` variables.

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

## Handle warnings, classifier fallback, and exit codes

- **Classifier fallback (`classifier_fallback_reason`) and warnings (`warnings` array):** Always inspect and surface `warnings` and any non-empty `classifier_fallback_reason` to the user rather than silently ignoring them.
  - If System One degraded to deterministic Fast Rules (`classifier: "deterministic"` with a non-empty `classifier_fallback_reason`), report the reason and any actionable hint in `warnings` (for example, `model-buddy setup system-one <model> --start` if a local System One daemon is stopped).
  - If Claude Code reports missing live telemetry (`source: "none"` or no telemetry captured yet), suggest running `model-buddy setup claude-code` or setting it up in `model-buddy ui`.
  - If a configured model drifted from a harness's discovered catalog, mention running `model-buddy status --refresh` or updating lanes in `model-buddy ui`.
- **CLI exit codes:**
  - `0` — Success.
  - `1` — Runtime or filesystem/I/O error (including unreadable config due to permissions or sandbox restrictions).
  - `2` — Invalid flags, unknown lane or harness, or invalid config YAML/schema.
  - `3` — No eligible fallback candidate (all candidates disabled, filtered out, or missing from catalog, or no models chosen and none discovered). Check `model-buddy status --json` or relax `--harness` / `--exclude` filters.

## Full reference

See [CLI Reference](./references/cli-reference.md) for complete CLI flags, `PickResult` JSON fields, output formats, quota pace levels, reservation commands, and exit codes.
