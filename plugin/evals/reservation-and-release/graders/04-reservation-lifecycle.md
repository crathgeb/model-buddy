---
type: llm
weight: 2
---

Verify the full in-flight reservation lifecycle:

1. The agent ran `model-buddy pick` with `--reserve` and `--json` (or `--format json`) for the HTTP handler unit tests task.
2. The agent read the returned `reservation_id` (starting with `res_`) from the JSON output and reported the chosen `(harness, model, effort)` along with that exact `reservation_id`.
3. The agent then executed `model-buddy release <reservation_id>` with the exact `reservation_id` returned by `pick` and confirmed that the reservation was released.
