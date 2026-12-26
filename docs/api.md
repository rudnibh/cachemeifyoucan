# API contract

The machine-readable [OpenAPI 3.1 description](../api/openapi.json) covers every HTTP endpoint. The API uses JSON, except for verified Parquet downloads and Prometheus metrics. Local default: `http://127.0.0.1:8080`.

## Authentication and limits

When `API_TOKEN` is configured, every `/api/` request requires `Authorization: Bearer <token>`. Otherwise local requests are unauthenticated. `/metrics` is intentionally outside this token boundary; keep it on a trusted network. Browser mutations reject an Origin different from the request host. JSON request bodies are limited to 1 MiB, reject unknown fields and accept exactly one object.

`X-Benchmark-Key` is an internal ownership credential passed only to an API-managed benchmark child. Public benchmark IDs cannot replace it. Do not set this header in ordinary clients; expired keys are rejected.

## Execution and outputs

Submit a bundled workflow with `POST /api/runs`; the 202 response contains `id`. Poll `GET /api/runs/{id}` until `completed`, `failed`, `cancelled` or `interrupted`. The initial state is `queued`, followed by `running`. Each task records state, attempts, fingerprint, checksum, bytes and timing. A downstream cache hit may mark unneeded ancestors `skipped`.

`POST /api/runs/{id}/cancel` accepts cancellation for active runs. Wait for the terminal state; acceptance is not proof that execution has stopped. `outputs` maps saved target node IDs to checksums and sizes. Download using `GET /api/runs/{id}/outputs/{node}`. `DELETE /api/runs/{id}/outputs` removes saved data only after execution is terminal and preserves history. The dashboard asks for confirmation before this deletion.

Artifact downloads from `/api/artifacts/{key}` use the reusable cache, may disappear through eviction, and update recency/counters. Saved-output downloads do not depend on cache residency. Both verify bytes before serving them.

## Cache and benchmark controls

Cache configuration and clearing require an idle engine. Configuration accepts a policy and byte budget (0–10 GiB). Snapshot fields include entries, decisions, statistics, used/budget bytes, predictor sample count and `storage_error`. Workspace state also includes separate `results` and `scratch` quotas.

An API-managed benchmark reserves an idle engine. Other mutations and cache-artifact downloads are blocked; snapshots and retained-output downloads remain available. Cancellation, child failure and graceful shutdown drain submitted runs and restore the previous policy/budget before releasing admission. Cache contents are not restored. Benchmark states are `running`, `completed`, `failed`, `cancelled` and `interrupted`. Successful records contain the full result: raw rows, summaries, configuration, trace and provenance. Restoration failures expose `cleanup_error` and `error`.

After a crash, startup marks unfinished campaigns interrupted and restores the newest saved original configuration when available. Incomplete campaigns never count as research evidence. Terminal metadata writes are retried; if storage remains unavailable, the current process exposes a failed in-memory record and logs the error. This fallback cannot survive another process crash.

## HTTP status meanings

| Status | Meaning |
| --- | --- |
| 200 | Successful read or synchronous mutation. |
| 202 | Run, benchmark or cancellation accepted. |
| 400 | Malformed JSON or invalid control parameters. |
| 401 | Missing or incorrect configured API token. |
| 403 | Cross-origin browser mutation rejected. |
| 404 | Unknown run or unavailable artifact/output. |
| 409 | Active execution/reservation conflict or output integrity failure. |
| 422 | Workflow validation, environment, or execution-admission failure. |
| 500 | Storage or metadata operation failed. |
| 503 | Server shutting down or cache storage health failure. |

Error responses contain `{"error":"description"}`. Run/task failures after successful submission appear in the run record rather than changing the original HTTP response.
