---
max_turns: 8
allowed_tools: [Skill, Read, Bash(model-buddy:*)]
tags: [reservations, lifecycle]
---

Before I spawn a sub-agent to write HTTP handler unit tests, pick the best model with an in-flight quota reservation, report the chosen harness, model, effort, and `reservation_id`, and then immediately release that reservation so no quota headroom remains held.
