# Implementation status

Last updated: 2026-12-27. Research campaign and publication validation are in progress.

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
- Atomic API admission for benchmark reservations, run submissions and cache changes; private benchmark ownership keys; artifact-read isolation during API-managed campaigns. Server-owned cleanup drains runs and restores policy/budget before release, including cancellation and graceful shutdown.
- React dashboard: Overview, DAG Studio, comparison, cache explorer, benchmark lab, infrastructure and research.
- Restrained light/pastel interface with grouped navigation, direct starter workflows, responsive layouts, and an optional saved dark theme; consistent cachemeifyoucan branding.
- GitHub Actions workflow for build, lint, race/scientific tests, live integration, and desktop/mobile browser checks.
- Retained terminal outputs independent of cache policy, with a separate byte quota, atomic publication, checksum-verified downloads, restart loading, and confirmed removal in the console.
- Native Makefile commands, Compose/Docker configuration, Prometheus/Grafana configuration.
- CERN import script, scientific figure generator, LaTeX research draft, README, contribution guide, MIT license and citation metadata.

- Hash-locked Python dependencies enforced in setup, Docker and CI; clean Python 3.12 test environment installed successfully.
- Cache storage failures are exposed, failed publication preserves previously indexed objects, and orphan collection follows successful index publication. Scratch reservations prevent concurrent run copies from exceeding their separate budget.
- OpenAPI contract, architecture/data-lifecycle documentation, crash recovery and operating procedures.
- Campaign output protection, owned subprocess cleanup and atomic status manifests. Report generation rejects incomplete matrices, trace/revision mismatches and stale summaries; figure manifests identify the source data.

## Verified

- `make build`: Go binaries, TypeScript checking and Vite production build passed.
- `make test`: Go race tests passed, including DAG, cache policies, budget enforcement, corruption, concurrent insertion, engine reuse/dedup, retry/cancellation with a test worker, restart records and API validation/authentication.
- Clean hash-locked Python 3.12 suite: 14 passed, including byte-for-byte deterministic ML outputs, numerical and particle operations, plus 11 importer cases for offline conversion/worker consumption, malformed sources, bounds, checksums, download provenance, failure cleanup and concurrent imports. ROOT-reader checks required execution outside the local sandbox.
- `go vet ./...` and Go formatting checks passed.
- Live integration passed cold/warm execution, changed-model reuse, corrupt-artifact recomputation, simultaneous workflow deduplication, cached/uncached numerical output equivalence, and numerical/particle workflows.
- GitHub pushes use the user's SSH remote.
- Hosted [GitHub Actions run 51578005639](https://github.com/rudnibh/cachemeifyoucan/actions/runs/51578005639) passed for commit `829bc0d`, including live integration and browser checks.
- Hosted CI also passed for importer commit `193e0f5` ([run 51589370320](https://github.com/rudnibh/cachemeifyoucan/actions/runs/51589370320)) and checkpoint `828f5e7` ([run 51589577263](https://github.com/rudnibh/cachemeifyoucan/actions/runs/51589577263)).
- Go race suite and `go vet ./...` pass after admission changes. New API tests cover overlapping submissions/reservations/cache changes, private-key isolation, artifact access, cancellation release and child-start failure release.
- The rebuilt server passes the expanded live integration suite, including a small API-managed real benchmark, private reservation use by the Python runner, and restoration of the previous policy/budget. This is a correctness check, not a comparative research campaign. Ruff passes for the updated integration script.
- Benchmark cleanup tests cover delayed worker termination, graceful shutdown, expired owner requests, subprocess groups and restoration failure reporting. Expanded live integration verifies cancellation of an API-managed campaign while a real worker run is active, zero remaining active runs, restored configuration and released admission.
- Real-worker cancellation now passes; the full live integration suite exits successfully and writes its report.
- `make lint` passes, including Ruff with numerical thread limits still configured before scientific imports.
- Six Playwright checks pass across desktop and mobile Chromium: all seven views, graph rendering, responsive widths, theme persistence, result downloads, and confirmation before deletion. Overview and Studio screenshots were visually reviewed. Tests use isolated UI fixtures; scientific results are verified separately by live integration.
- Result-store race tests cover quota enforcement under concurrent admission, corruption, restart persistence, deletion, invalid names, and accounting for unpublished crash leftovers. Live integration verifies downloads after cache clearing and no-cache execution, plus rejection and removal of a corrupted retained output.
- Hosted [run 51982795121](https://github.com/rudnibh/cachemeifyoucan/actions/runs/51982795121) passed for `429f143`, including Chromium, Firefox and WebKit checks, an actual Compose image build/deployment with PostgreSQL, Redis and two workers, API restart, and LaTeX compilation.
- Live CERN source download, conversion and worker consumption passed for a 1,000-row subset; see [dataset provenance](datasets.md).
- Twelve reporting/campaign unit checks pass locally, covering complete reports, incomplete/duplicate trials, tampered summaries/traces, configuration and engine mismatches, output protection and subprocess cancellation/failure cleanup.

## Local validation environment

Browser checks used Node 22 and the existing local Chrome executable. The installed Node 26 stalls the pinned Playwright release; use Node 22 for browser tests. CI uses Node 22 and downloads Playwright Chromium; its hosted run also passed.

## Not yet completed or validated

- Actual repeated benchmark campaign, generated research figures and evaluated policy results. No benchmark superiority claim is justified.
- Exhaustive metrics and reliability review beyond the release regression suite.
- Optional S3 adapter and remote-volume deployment support.

## Architectural limits

- Exactly one orchestrator owns a local artifact volume. Workers share a filesystem; private-network gRPC uses plaintext.
- Cache byte budgets exclude metadata, process memory and experiment history. Run scratch has its own 2 GiB default quota; startup leftovers count toward it. Worker staging is bounded to 128 MiB per output, not by the run-scratch quota.
- Interrupted runs require explicit resubmission, which reuses verified cached stages.
- Predictor model and decision journal are process-local; cache entries persist, and snapshots are mirrored to PostgreSQL.
- Task CPU measures scientific child work, not total system CPU including orchestration and process startup.
- Saved targets have a separate 1 GiB default quota and survive cache clearing. There is no automatic output archival; users remove saved files explicitly. Old runs have no retroactive output recovery. Crash leftovers count against the result quota and require operator inspection before removal.
- Resource envelopes, policy accounting and persistence failure handling need additional review before production use. Startup marks unfinished benchmarks interrupted and restores the newest saved original configuration. Terminal benchmark metadata writes are retried; persistent failure is exposed in an in-memory fallback that cannot survive another crash. The standalone CLI requires a dedicated idle instance; server cleanup applies to API-managed campaigns.
