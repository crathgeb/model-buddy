---
type: llm
weight: 2
---

Verify the normal vs. critical comparison:

1. The agent called `model-buddy pick` twice with JSON output (`--json` or `--format json`) for the production auth outage root-cause task: once WITHOUT `--critical` and once WITH `--critical` (and without `--reserve`).
2. The response accurately reports and compares both CLI results using the actual JSON output, explicitly covering `critical` (`false` vs `true`), `reason`, and `skipped` candidates (and explaining accurately why the picks differed or why both selected the same candidate under current quota conditions).
3. The response correctly explains the role of `--critical` (allowing a task to consume reserved quota headroom) and surfaces any CLI warnings if present.
