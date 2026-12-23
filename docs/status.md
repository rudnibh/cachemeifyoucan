# Implementation status

Last updated: 2026-12-23. Work paused at the user's request.

This is an experimental research system. Implemented does not mean production validated. The full original scope is not complete.

## Implemented

- Go DAG validation, cycle detection, deterministic dependency fingerprints and lazy target traversal.
- Independent branches and experiments, worker pool, bounded retries, cancellation API and restart interruption records.
- Per-key coordination, atomic content-addressed writes, deduplication, integrity checks and byte budgets.
- Ten cache policies, horizon-delayed online logistic predictor, heuristic fallback and decision journal.
- PostgreSQL metadata mode, local journal mode, Redis expiring worker metadata.
- gRPC/Protobuf Python workers with child-process execution and Arrow/Parquet output.
- Real digits ML, numerical and deterministic synthetic particle workflows.
- Standalone real benchmark CLI and explicitly labeled Go trace replay using the same policy package.
- React dashboard: Overview, DAG Studio, comparison, cache explorer, benchmark lab, infrastructure and research.
- Native Makefile commands, Compose/Docker configuration, Prometheus/Grafana configuration.
- CERN import script, scientific figure generator, LaTeX research draft, README, contribution guide, MIT license and citation metadata.

## Verified

- `make build`: Go binaries, TypeScript checking and Vite production build passed.
- `make test`: Go race tests passed, including DAG, cache policies, budget enforcement, corruption, concurrent insertion, engine reuse/dedup, retry/cancellation with a test worker, restart records and API validation/authentication.
- Python scientific tests: 3 passed, including byte-for-byte deterministic ML outputs, numerical and particle operations, validation and bounds.
- `go vet ./...` and Go formatting checks passed.
- Live integration passed cold/warm execution, changed-model reuse, corrupt-artifact recomputation, simultaneous workflow deduplication, cached/uncached numerical output equivalence, and numerical/particle workflows.
- GitHub pushes use the user's SSH remote.

## Known failing checks — not suppressed

- `scripts/integration.py` fails its final cancellation-state assertion with a real gRPC worker. The earlier checks pass, but the full integration suite is **not passing**. No final integration result file is written on this failure.
- `make lint` fails Python Ruff checks: unused `sys` in `benchmarks/run.py`; imports following numerical-thread environment configuration in `workers/server.py`. Bootstrap imports in recently added scripts also need review. Thread limits must remain configured before numerical imports.

## Not yet completed or validated

- Browser E2E tests and responsive browser QA. Chromium installation was interrupted when work was paused.
- Docker Compose runtime validation: the local machine has Docker CLI but no Compose command available.
- GitHub Actions CI and browser test configuration.
- Actual repeated benchmark campaign, generated research figures and evaluated policy results. No benchmark superiority claim is justified.
- LaTeX compilation: pdflatex was not available on the local PATH.
- CERN download/conversion validation and complete dataset provenance documentation.
- Detailed security, dataset, policy and methodology documents linked from the README; these links are planned and not all files exist yet.
- Full dependency lock coverage for Python transitives, hardened storage/scratch quotas, exhaustive metrics and reliability review.
- Optional S3 adapter and remote-volume deployment support.

## Architectural limits

- Exactly one orchestrator owns a local artifact volume. Workers share a filesystem; private-network gRPC uses plaintext.
- Cache byte budgets exclude active-run scratch, metadata, process memory and experiment history.
- Interrupted runs require explicit resubmission, which reuses verified cached stages.
- Predictor model and decision journal are process-local; cache entries persist, and snapshots are mirrored to PostgreSQL.
- Task CPU measures scientific child work, not total system CPU including orchestration and process startup.
- Terminal output retrieval currently depends on cache retention; no-cache output preservation needs further work.
- Resource envelopes, benchmark isolation, policy accounting and persistence failure handling need additional review before production use.
