---
type: llm
weight: 2
---

Evaluate ONLY the agent's final response text (CLI invocations and flags are verified separately by deterministic graders).

Verify that the response accurately reports the filtered routing decision:

1. Reports `claude-code` (or Claude Code) as the selected harness, `haiku` as the selected model, and `quick` as the routing lane (note: `haiku` in the `quick` lane uses an empty/default effort, so reporting none/default or omitting effort is acceptable).
2. Clearly explains that Antigravity was excluded/skipped due to the harness filter.
