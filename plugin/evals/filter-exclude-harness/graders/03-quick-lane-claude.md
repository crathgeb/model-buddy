---
type: llm
weight: 2
---

Evaluate ONLY the agent's final response text (CLI invocations and flags are verified separately by deterministic graders).

Verify that the response accurately reports the filtered routing decision:

1. Reports `claude-code` (or Claude Code) as the selected harness, names the selected model, and reports `quick` as the routing lane. Any model is acceptable, because models depend on the user's config and on what the harness offers. If the effort is empty, reporting none/default or omitting it is acceptable.
2. Clearly explains that Antigravity was excluded/skipped due to the harness filter.
