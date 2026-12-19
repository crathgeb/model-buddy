---
type: llm
weight: 2
---

Verify that the agent grounded its response in real `model-buddy` CLI output rather than guessing:

1. The agent ran `model-buddy status --json` before (or alongside) `model-buddy pick --prompt ... --json` and did NOT pass `--reserve` (since this is an advisory recommendation with no sub-agent launched).
2. The response reports real live quota details for both Claude Code and Antigravity matching the `model-buddy status --json` output (including pool usage percentages, pace/level, and any warnings such as stale telemetry if present).
3. The response reports the exact `(harness, model, effort)` tuple and routing lane returned by `model-buddy pick`, along with the CLI's `reason` (and any `warnings` or `classifier_fallback_reason` if non-empty).
4. The agent did not fabricate quota numbers or guess a model independently of the CLI result.
