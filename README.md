<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-lockup-dark.svg">
    <img src="docs/assets/logo-lockup-light.svg" width="420" alt="model-buddy — Routing &amp; Quota">
  </picture>
</p>

`model-buddy` is a single Go binary that picks the best harness, model, and effort level for a coding task based on your routing lanes and live subscription limits.

Use it from scripts and coding agents via the CLI, or configure and test everything in the local web UI.

## Install

One-line installer (macOS and Linux, `amd64`/`arm64`; verifies the SHA-256 checksum):

```bash
curl -fsSL https://raw.githubusercontent.com/crathgeb/model-buddy/main/scripts/install.sh | sh
```

It installs to `$INSTALL_DIR` if set, else `/usr/local/bin` when writable, else `~/.local/bin` (make sure that is on your `PATH`). Set `MODEL_BUDDY_VERSION=X.Y.Z` to pin a version.

Or build from source (requires Go 1.25+):

```bash
go build -o ~/.local/bin/model-buddy ./cmd/model-buddy
```

### Updating

```bash
model-buddy update --check          # is a newer release available?
model-buddy update                  # prompts, then replaces the binary in place
model-buddy update --yes            # no prompt
model-buddy update --version 0.2.0  # install a specific version (downgrades are refused)
```

Add `--json` (with `--check` or `--yes`) for machine-readable output. Homebrew installs are upgraded through `brew`. Only `update` and `ui` ever touch the network; `pick`, `status`, `release` and `record` stay fully offline. The Web UI also shows the current version in the sidebar footer and, when a newer release exists, an **Update & Restart** card (the server re-execs itself in place; the page is never reloaded automatically). Update checks are cached for 6 hours in `~/.local/state/model-buddy/update-check.json`.

## Quickstart

Launch the local web UI to configure harnesses, routing lanes, quota policy (`spread`, `smart`, or `quality`), and classifier:

```bash
model-buddy ui
```

This opens at `http://127.0.0.1:4317`. From the terminal, check live quota usage and request a recommendation:

```bash
model-buddy status
model-buddy pick --prompt "Debug race condition in OAuth token refresh" --json
```

model-buddy ships no model names. Models and effort levels come from what your installed harnesses report, from observed usage, and from your own config. Until you choose models for a lane, it uses each harness's own default model; choose your own under **Routing Lanes** and save.

## Web UI

Run `model-buddy ui` to manage harnesses, routing lanes, quota limits, and classifiers in your browser—and inspect real dispatches or test how tasks route before wiring up your scripts.

![Harnesses overview showing live quota pools for Claude Code, Antigravity, and Codex CLI](docs/screenshots/harnesses.png)

![Try It Out simulator showing a quota-paced fallback decision in the embedded terminal](docs/screenshots/try-it-out.png)

<details>
<summary>More screenshots (Routing Lanes, Quota Policy, Classification, and Audit Log)</summary>

**Routing Lanes** — Match tasks by tag or description and set the cascading fallback order for each lane:

![Routing Lanes editor with lane description, classification tags, and fallback order](docs/screenshots/routing-lanes.png)

**Quota Policy** — Choose how early to shift work onto fallback models as usage climbs:

![Quota Policy presets: Spread Load, Smart Pace, and Quality First](docs/screenshots/quota-policy.png)

**Classification** — Pick Fast Rules, System One (`kev`, `openjev`, or hosted `jev-api`), or a Harness LLM to match prompts to lanes:

![Classification page showing Fast Rules, System One models, and Harness LLM](docs/screenshots/decision-making.png)

**Audit Log** — Inspect real `model-buddy pick` dispatches with quota snapshots, skipped fallbacks, and exact CLI commands:

![Audit Log table with a quota-paced fallback entry open in the push-over inspector](docs/screenshots/audit-log.png)

</details>

## Common CLI Examples

```bash
# Read a prompt from stdin
echo "Refactor SQLite migration locks" | model-buddy pick --prompt - --json

# Pick an explicit lane or mark a task critical
model-buddy pick --lane hard --critical --json

# Limit to one harness or exclude a harness / harness:model
model-buddy pick --prompt "Write unit tests" --harness antigravity --exclude "antigravity:<model-id>" --format json

# Output CLI flags directly, or export shell variables with a reservation
model-buddy pick --prompt "Fix typo in README" --format flags
eval "$(model-buddy pick --prompt "Audit auth middleware" --reserve --format env)"
# ... run sub-agent ...
model-buddy release "$MODEL_BUDDY_RESERVATION_ID"

# Check status and force a live quota refresh
model-buddy status --refresh --json

# Set up harness telemetry or install a System One classifier
model-buddy setup claude-code
model-buddy setup antigravity
model-buddy setup system-one kev
```

Exit codes: `0` ok, `1` error, `2` bad flags or config, `3` no eligible fallback.

## Agent Plugin & Skill

The `plugin/` folder bundles a skill teaching coding agents when and how to run the `model-buddy` CLI to pick models, read live quota status, and release in-flight reservations. Make sure `model-buddy` is built and on your `PATH` first.

- **Claude Code:**

  ```bash
  claude plugin marketplace add crathgeb/model-buddy
  claude plugin install model-buddy@model-buddy
  ```

- **Antigravity:**

  ```bash
  agy plugin install https://github.com/crathgeb/model-buddy/tree/main/plugin
  ```

- **Codex & other Agent Skills hosts:**

  Copy or symlink `plugin/skills/model-buddy` into your host's skills directory:

  ```bash
  # Codex
  ln -s "$(pwd)/plugin/skills/model-buddy" ~/.codex/skills/model-buddy

  # Other Agent Skills directories (~/.gemini/config/skills/ or .agents/skills/)
  ln -s "$(pwd)/plugin/skills/model-buddy" .agents/skills/model-buddy
  ```

## Harnesses

- **Claude Code (`claude-code`)** — Discovers Claude aliases and settings; run `model-buddy setup claude-code` (or use the UI) to capture live usage with a `statusLine` wrapper that preserves any existing `statusLine` command.
- **Antigravity (`antigravity`)** — Reads available models via `agy models` and per-pool usage via `agy usage --json`.
- **Codex (`codex`)** — Reads baseline and observed models plus live rate limits from `~/.codex/sessions/`.

To plug in any other CLI tool, add a `custom` harness in `~/.config/model-buddy/config.yaml`:

```yaml
harnesses:
  my-cli:
    enabled: true
    type: custom
    binary: my-cli
    discover_cmd: my-cli models --json
    usage_cmd: my-cli usage --json
    model_flag: --model
    effort_flag: --effort
    default_pool: my-cli-main
```

## Classifiers

- **Fast Rules** *(default)* — Matches lane tags against the prompt and `--tags` locally in ~1ms.
- **System One** — Uses a small classification model: `kev` *(recommended, local via `git` + `uv`)*, `openjev` *(local CUDA or remote endpoint)*, or `jev-api` *(hosted API using `TYPESAFE_API_KEY`)*.
- **Harness LLM** — Calls a fast model through `agy` or `claude` to choose a lane.

If System One or Harness LLM is unreachable, times out, or returns invalid output, `model-buddy` automatically falls back to Fast Rules.

## Config, Tests & Docs

- Config: `~/.config/model-buddy/config.yaml` (honors `XDG_CONFIG_HOME`)
- State & cache: `~/.local/state/model-buddy/` (honors `XDG_STATE_HOME`)
- CLI & engine tests: `go test -race -count=1 ./...`
- Agent skill evals (`plugin/evals/`): `claude plugin eval ./plugin --allow-tools "Bash(model-buddy:*)"` *(runs inside an isolated per-run `HOME`/`XDG_CONFIG_HOME`/`XDG_STATE_HOME` sandbox using built-in default config and ephemeral state, leaving `~/.config/model-buddy/config.yaml` and `~/.local/state/model-buddy/` untouched)*
- Full technical details: [docs/spec.md](docs/spec.md)
