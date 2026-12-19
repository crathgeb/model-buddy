---
type: llm
weight: 2
---

Evaluate ONLY the agent's final response text (CLI invocations and flags are verified separately by deterministic graders).

Verify that the response accurately compares the normal and critical-priority routing results:

1. Compares the normal (`critical: false`) and critical (`critical: true`) routing results, covering the selected harness, model, effort, `reason`, and `skipped` candidates (noting when `skipped` is empty or listing any skipped candidates).
2. Accurately explains why the normal and critical picks matched or differed under the current quota state.
3. Correctly explains the purpose of `--critical` (allowing a task to use reserved quota headroom when a pool is running hot or in reserve).
