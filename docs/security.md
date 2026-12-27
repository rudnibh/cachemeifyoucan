# Security and deployment limits

cachemeifyoucan is a trusted, single-operator research system, not a hardened public or multi-tenant service. Keep it on loopback or a trusted private network. The following describes implementation boundaries, not a security certification.

## Access and execution

The API supports an optional shared bearer token and same-host Origin checks for mutations. There is no tenant isolation, role-based authorization or user audit identity. Static assets and `/metrics` are not protected by the API bearer check; metrics may disclose operational information. The application does not terminate TLS. Workers use plaintext, unauthenticated gRPC and must remain on a trusted network with trusted filesystem access.

Workflow operations are allowlisted: uploaded Python, shell commands, arbitrary download URLs and pickle payloads are not accepted. This reduces exposure but is not a sandbox for hostile inputs. Scientific parsing and native numerical libraries still run as the worker user. Treat workflow authors and imported datasets as trusted.

Native workers use child processes, deadlines, CPU/file limits and single-thread numerical settings. Declared task memory is validated but is not a native per-task hard memory limit. Hosted CI verifies the Compose deployment; this does not establish resource isolation under hostile load. Before any broader deployment, review authentication, TLS, network isolation, parser risks, resource accounting and persistence behavior together.

## Storage ownership and quotas

Exactly one orchestrator owns a data root, enforced by a local lock. Workers share that volume. This is not a distributed-storage or multi-orchestrator design.

| Storage | Current boundary |
| --- | --- |
| Reusable cache | `CACHE_BUDGET_BYTES`, default 64 MiB; unique artifact bytes only. |
| Saved target outputs | `RESULT_BUDGET_BYTES`, default 1 GiB; separate from cache and never automatically evicted. |
| Individual artifacts | Maximum 128 MiB. |
| Run scratch | `SCRATCH_BUDGET_BYTES`, default 2 GiB; reservations cover concurrent run-owned copies and startup leftovers. Worker staging is separate, limited to 128 MiB per output. |
| Metadata, logs, database, memory | Not covered by artifact budgets; require separate capacity monitoring. |

Result publication stages all targets before making a manifest visible. Downloads check file size and checksum. Removing saved outputs preserves run history and reusable cache. Old runs have no retroactive output recovery. Crash leftovers count against the result quota and need operator inspection; do not delete active scratch or pending directories while the engine is running.

Workflow validation limits node count to 100, task timeouts to 300 seconds and active runs to 16. These are not complete denial-of-service protections. Cache persistence faults fail explicitly, and API-managed benchmark admission is serialized with mutation controls. See [recovery procedures](operations.md) for storage-fault and interrupted-campaign handling.

## Local operation

Compose configures loopback service bindings, private database/Redis networking, non-root application processes and constrained containers. Hosted CI builds the images and verifies PostgreSQL, Redis, two workers, reuse and API restart. The local Docker daemon remains unavailable. Do not infer public-deployment safety from functional deployment tests.

Keep `.env`, tokens, database credentials and private datasets out of commits. Review benchmark exports for private paths and infrastructure details before publication. Set your own passwords from [.env.example](../.env.example). For an existing PostgreSQL volume, retain its actual role/database via `POSTGRES_USER` and `POSTGRES_DB`; changing defaults does not migrate it. Never delete a volume to resolve a naming mismatch without an explicit recovery plan.

For consistent backups, stop submissions and services, then preserve the entire data root plus matching PostgreSQL metadata when used. Retain imported datasets and provenance manifests. Predictor state is process-local and is not restored from cache metadata. Interrupted runs require explicit resubmission; verified reusable stages may then be reused.

`make clean` removes build/test products, not retained scientific results. Download and verify important outputs before explicit deletion. There is no automatic archival service. See [status](status.md) for validated behavior and [methodology](methodology.md) before running benchmarks against an instance with existing work.
