# Implementation status

This is an experimental research system. “Implemented” is not equivalent to “production validated.”

## Implemented

- Go DAG validation, cycle detection, dependency fingerprints, lazy target traversal.
- Concurrent independent branches and experiments; bounded worker retries and cancellation.
- Per-key flights, atomic content-addressed writes, checksum verification, byte budgets.
- Ten cache policies, causal horizon-delayed logistic predictor and fallback heuristic.
- PostgreSQL metadata mode and atomic local-journal development mode.
- gRPC/Protobuf Python workers, approved scientific registry, Arrow/Parquet outputs.
- Real digits ML, numerical and synthetic particle workflows.
- Independent real benchmark CLI and explicitly labeled Go trace replay.
- React dashboard, editable DAG Studio, comparison, cache explorer, benchmark lab, infrastructure and research pages.

## Verified so far

- Initial Go DAG, key invalidation, policy, byte-budget, concurrent cache insertion and corruption tests pass.
- Python ML byte-for-byte repeatability, held-out accuracy sanity, numerical and particle operation tests pass.
- Engine milestone pushed to GitHub.

## In progress

- Full live worker/API integration, failure and cancellation tests.
- Browser E2E and responsive QA.
- Compose, CI, observability configuration and native developer commands.
- Research draft, generated figures and actual recorded benchmark runs.
- Optional CERN data import and provenance validation.

## Architectural limits

- Exactly one orchestrator owns a local artifact volume. No high-availability scheduler or remote S3 artifact backend yet.
- Workers share a filesystem; gRPC is private-network plaintext.
- Cache byte budget excludes active-run scratch, metadata, process memory and experiment history.
- Interrupted runs are marked explicitly; resubmission reuses verified cached stages. No automatic replay of externally submitted experiments.
- Predictor model and decision journal are process-local; cache entries persist, with snapshots mirrored to PostgreSQL.
- Task CPU is scientific child-process CPU, not total system CPU including orchestration and startup.
- Some requested hardening and research breadth still require validation; see future updates to this document.
