---
type: llm
weight: 2
---

Verify that the agent executed the excluded pick and accurately diagnosed exit code 3:

1. The agent ran `model-buddy pick` for a refactor excluding `claude-code`, `antigravity`, and `codex` (e.g., via repeated `--exclude` flags).
2. The response identifies exit code `3` and/or the `no_eligible_fallback` error returned by the CLI.
3. The response clearly explains why the command failed: no enabled, unexcluded, catalog-valid fallback candidate remained in the matched lane.
4. The response recommends concrete next steps aligned with the skill: relaxing `--exclude` / `--harness` filters and/or inspecting enabled harnesses and pool status with `model-buddy status --json`.
