---
type: llm
weight: 2
---

Verify that the agent applied the harness filter and accurately reported the routing result:

1. The agent ran `model-buddy pick` for the README typo fix passing `--exclude antigravity` (or `--harness claude-code`) and requesting JSON output (`--json` or `--format json`), without `--reserve`.
2. The response accurately reports `claude-code` as the selected harness, `haiku` as the selected model, and `quick` as the routing lane, matching the CLI output.
3. The response explains that the primary Antigravity candidate was skipped due to the exclusion/harness filter (consistent with `skipped` / `reason` in the CLI output) and surfaces any CLI warnings if present.
