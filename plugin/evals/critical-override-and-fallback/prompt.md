---
max_turns: 8
allowed_tools: [Skill, Read, Bash(model-buddy:*)]
tags: [critical, fallback]
---

I am investigating the root cause of a production auth outage. Compare the normal model pick against the critical-priority pick for this task, and explain any differences (or why both select the same candidate) using the returned JSON fields (`critical`, `reason`, and `skipped`). Do not reserve quota.
