# Architecture and data lifecycle

cachemeifyoucan supports one Go orchestrator and a pool of Python workers sharing one filesystem. Native development uses a local metadata journal. Compose uses PostgreSQL for durable experiment records and Redis for short-lived worker snapshots. Redis is not the source of truth for runs, artifacts or cache decisions.

```mermaid
flowchart TD
    Client[Console or CLI] --> API[HTTP API and admission control]
    API --> Engine[DAG scheduler]
    Engine --> Cache[Reusable cache and policy]
    Engine --> Pool[gRPC worker pool]
    Pool --> Worker[Python worker child process]
    Worker --> Staging[Worker staging file]
    Staging --> Verify[Orchestrator size and checksum verification]
    Verify --> Scratch[Run scratch]
    Verify --> Cache
    Scratch --> Results[Retained target outputs]
    Engine --> Metadata[PostgreSQL or local journal]
    Cache --> CAS[Local content-addressed objects and index]
    API --> Results
```

## Submission and execution

The API validates request size, authentication and mutation origin, then checks admission under its control mutex. An API-managed benchmark reserves this same boundary. Ordinary workflow execution proceeds concurrently after admission; the control mutex is not held throughout scientific work.

The engine validates operation names, arity, resource bounds, node identities and acyclicity. It requires a compatible worker environment and fills omitted environment fingerprints. Node keys combine operation/version, canonical parameters, environment and ordered upstream keys. The environment fingerprint covers scientific package versions, operation source, thread settings and the bundled digits dataset. Non-cacheable ancestry salts descendants with a run identity to prevent cross-run reuse.

Execution starts at requested targets. A verified downstream hit can satisfy a target without executing its ancestors. Otherwise the engine recursively resolves dependencies, schedules independent branches and coordinates identical keys within and across runs. A waiting run rechecks reusable storage after the active computation finishes; a bypassed/nonresident artifact may still require recomputation.

Each worker accepts one active operation. Scientific execution runs in a child process with a deadline and CPU/file limits. Only registry operations are permitted. Workers write Parquet to staging and return a relative path, checksum, byte count and measured operation/CPU timing. The orchestrator validates the path, size and bytes before using the output. Worker staging is not a durable publication channel.

## Three separate storage lifetimes

| Store | Purpose | Removal boundary |
| --- | --- | --- |
| `cache/` | Reusable intermediate artifacts and index | Byte-budget policy eviction or explicit cache clearing. |
| `runs/` | Input/output copies needed during execution | Run cleanup; interrupted leftovers remain counted after restart. |
| `results/` | Published requested targets | Explicit saved-output deletion, independent of cache residency. |

The cache accounts for unique object bytes, so multiple keys may reference one blob. Atomic index publication precedes reclaiming unreferenced blobs. Integrity failures invalidate a hit and allow recomputation; persistent storage failures are exposed as faults rather than silently serving stale in-memory state.

Scratch writes reserve their bytes before writing. Saved targets are staged and checksummed before the result manifest is published. A run is not successfully complete until target retention succeeds. These stores have independent quotas; cache eviction cannot reclaim saved outputs or active scratch. Metadata, imported datasets and logs require additional disk capacity.

## Durable records and recovery

Run/task transitions are recorded through the metadata repository. Startup reloads prior runs and marks unfinished execution interrupted. It does not automatically restart scientific operations. Resubmission creates a new run that may reuse verified cache entries. Published outputs remain available after restart and cache clearing.

Benchmark cleanup terminates owned child processes, cancels and drains engine runs, restores the previous policy/budget, and then releases admission. It does not restore old cache contents. On restart, saved unfinished benchmark records become interrupted and the newest recorded original configuration is restored when available. Failed terminal writes have bounded retries and a process-local fallback; unavailable durable storage cannot be hidden by this fallback.

Predictor weights, pending labels and the decision journal are process-local. Cache entries persist, but restarting is not equivalent to resuming the same learned policy state. Replay simulations use the same policy scoring code with synthetic event costs; they do not model the worker or persistence paths shown above.

## Implementation map

| Component | Source |
| --- | --- |
| Startup, volume lock and shutdown | [cmd/server](../cmd/server/main.go) |
| HTTP routes, reservation and recovery | [internal/api](../internal/api/) |
| DAG validation and fingerprints | [internal/dag](../internal/dag/) |
| Scheduling, coordination and scratch | [internal/engine](../internal/engine/) |
| Policy, predictor and content store | [internal/cache](../internal/cache/) |
| Retained results | [internal/results](../internal/results/) |
| Worker protocol and approved operations | [proto](../proto/worker.proto), [workers](../workers/) |
| Measurements and replay | [benchmarks](../benchmarks/run.py), [cmd/replay](../cmd/replay/main.go) |

See [API contract](api.md), [policy definitions](policies.md), [operating procedures](operations.md), and [security boundaries](security.md). Multi-orchestrator volumes, object-storage adapters and multi-tenant hosting are outside this local research architecture.
