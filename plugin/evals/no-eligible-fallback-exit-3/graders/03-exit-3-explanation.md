---
type: llm
weight: 2
---

Evaluate ONLY the agent's final response text (CLI invocations and flags are verified separately by deterministic graders).

Verify that the response accurately diagnoses the exit code 3 failure and recommends concrete next steps:

1. Identifies exit code `3` and/or the `no_eligible_fallback` error.
2. Clearly explains why no eligible fallback remained when all enabled harnesses were excluded.
3. Suggests concrete next steps to resolve the failure, such as relaxing `--exclude` / `--harness` filters or checking enabled harnesses and pool status with `model-buddy status --json`.
