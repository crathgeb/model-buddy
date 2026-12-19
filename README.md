# model-buddy

`model-buddy` is a single Go binary that picks the best harness, model, and effort level for a coding task based on your routing lanes and live subscription limits.

Use it from scripts and agents via the CLI, connect it to an agent host over MCP, or configure and test everything in the local web UI.

## Install

Requires Go 1.25+.

```bash
go build -o ~/.local/bin/model-buddy ./cmd/model-buddy
```

Make sure `~/.local/bin` is on your `PATH`.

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

## Web UI

Run `model-buddy ui` to manage harnesses, routing lanes, quota limits, and classifiers in your browser—and test how tasks route before wiring up your scripts.

![Harnesses overview showing live quota pools and discovered models](docs/screenshots/harnesses.png)

![Try It Out simulator showing a quota-paced fallback decision](docs/screenshots/try-it-out.png)

<details>
<summary>More screenshots (Routing Lanes, Quota Policy, and Decision Making)</summary>

**Routing Lanes** — Match tasks by tag and set the fallback order for each lane:

![Routing Lanes editor with classification tags and fallback order](docs/screenshots/routing-lanes.png)

**Quota Policy** — Choose how early to shift work onto fallback models as usage climbs:

![Quota Policy presets: Spread Load, Smart Pace, and Quality First](docs/screenshots/quota-policy.png)

**Decision Making** — Pick Fast Rules, System One (`kev`, `openjev`, or hosted `jev-api`), or a Harness LLM to match prompts to lanes:

![Decision Making step showing Fast Rules, System One models, and Harness LLM](docs/screenshots/decision-making.png)

</details>

## Common CLI Examples

```bash
# Read a prompt from stdin
echo "Refactor SQLite migration locks" | model-buddy pick --prompt - --json

# Pick an explicit lane or mark a task critical
model-buddy pick --lane hard --critical --json

# Limit to one harness or exclude a harness / harness:model
model-buddy pick --prompt "Write unit tests" --harness antigravity --exclude antigravity:claude-sonnet-5-5 --format json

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

## MCP Server

Add `model-buddy mcp` to your MCP client configuration:

```json
{
  "mcpServers": {
    "model-buddy": {
      "command": "model-buddy",
      "args": ["mcp"]
    }
  }
}
```

Tools:
- `recommend_model` — Pick a harness, model, and effort level for a prompt, lane, or tag list.
- `quota_status` — Show live weekly and 5-hour usage across enabled harnesses.
- `list_lanes` — List configured routing lanes, tags, and fallback order.

## Agent Plugin & Skill

The `plugin/` folder bundles the `model-buddy` MCP server config and a skill teaching agents when and how to route tasks, read quota status, and release reservations. Make sure `model-buddy` is built and on your `PATH` first.

- **Antigravity:**

  ```bash
  agy plugin install ./plugin
  ```

- **Claude Code:**

  ```bash
  # Load the full plugin (MCP server + skill)
  claude --plugin-dir ./plugin

  # Or install just the skill into your user skills folder
  ln -s "$(pwd)/plugin/skills/model-buddy" ~/.claude/skills/model-buddy
  ```

- **Codex & other Agent Skills hosts:**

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
- Run tests: `go test -race ./...`
- Full technical details: [docs/spec.md](docs/spec.md)
