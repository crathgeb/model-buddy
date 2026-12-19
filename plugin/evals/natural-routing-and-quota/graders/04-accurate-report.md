---
type: llm
weight: 2
---

Evaluate ONLY the agent's final response text (CLI invocations and flags are verified separately by deterministic graders).

Verify that the response provides an accurate, grounded quota status and routing recommendation:

1. Reports the quota status and telemetry state for both Claude Code and Antigravity (including pool usage/pace/level where available, and any missing telemetry, stale data, or sandbox/permission warnings if present).
2. Reports a concrete recommended harness, model, effort level, and routing lane (e.g. `hard`) grounded in `model-buddy` output rather than guessing.
3. Explains the routing reason grounded in `model-buddy` output (and surfaces any CLI warnings or `classifier_fallback_reason` if reported) without fabricating quota numbers.
