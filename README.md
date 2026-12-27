# cachemeifyoucan

**Compute once. Experiment freely. Verify the savings.**

An open-source scientific workflow engine that executes directed acyclic graphs, stores intermediate numerical results, and reuses verified artifacts across experiments. Go orchestrates approved Python operations; a React research console exposes execution, lineage, cache decisions, and reproducible benchmarks.

**Status: experimental, under active development.** The core engine and dashboard are implemented. Production readiness is not claimed. See [implementation status](docs/status.md) for tested capabilities and remaining limits. No benchmark results are prepopulated or invented.

## Architecture

See the [architecture and data lifecycle](docs/architecture.md) for execution, storage ownership and recovery details.

```mermaid
flowchart LR
    UI[React + TypeScript console] --> API[Go REST API]
    CLI[CLI / benchmarks] --> API
    API --> DAG[DAG validation + lazy scheduler]
    DAG --> CACHE[Cache policy manager]
    CACHE --> STORE[Content-addressed Parquet store]
    DAG <-->|gRPC + Protobuf| WORKERS[Python scientific workers]
    WORKERS <--> STORE
    API --> PG[PostgreSQL metadata]
    API --> REDIS[Redis worker metadata]
    API --> PROM[Prometheus]
    PROM --> GRAF[Grafana]
```

One orchestrator owns each artifact volume. Independent Python workers execute tasks in cancellable child processes. All workers share the local artifact volume. Native development substitutes an atomic file journal for PostgreSQL; Compose uses PostgreSQL and Redis.

## Quick start

Requirements: Go 1.24+, Python 3.12–3.14, Node 22 (recommended for browser tests), and `uv` (or Docker with Compose v2). Python direct and transitive dependencies are hash-locked in `workers/requirements.lock`; setup, Docker and CI enforce this lock. Regenerate intentionally with `uv pip compile workers/requirements.txt --python-version 3.12 --generate-hashes --output-file workers/requirements.lock`. Numerical dependencies and frontend packages require a one-time download. The demo subsequently works offline, without GPUs or paid services.

```bash
git clone git@github.com:rudnibh/cachemeifyoucan.git
cd cachemeifyoucan
make setup
make dev
```

Open **http://localhost:8080**. `make dev` serves the built dashboard, starts two local Python workers, and uses `var/` for artifacts and metadata. Stop with Ctrl+C. For frontend hot reload, run `npm --prefix frontend run dev` separately.

```bash
make demo             # real cold ML run, changed model parameter, verified reuse
make test             # Go race tests and Python scientific tests
make benchmark-quick  # real measured policy comparison
make benchmark-full   # all policies, multiple byte budgets, repeated trials
make figures          # plots generated only from existing benchmark results
make paper            # LaTeX paper; requires pdflatex
```

Docker deployment:

```bash
cp .env.example .env
# Set local PostgreSQL and Grafana passwords in .env.
docker compose up --build -d
# Optional monitoring:
docker compose --profile monitoring up -d
```

The default deployment binds its public services to loopback. It is a trusted local research system, not a multi-tenant Internet service. Read [security and deployment limits](docs/security.md) before exposing any service.

API clients: [OpenAPI specification](api/openapi.json), [HTTP contract](docs/api.md), and [operations/recovery guide](docs/operations.md).

## Execute workflows

```bash
bin/cachectl run workflows/ml.json
bin/cachectl runs
bin/cachectl cache
curl -H 'Content-Type: application/json' \
  --data-binary @workflows/numerical.json http://localhost:8080/api/runs
```

The Studio supports templates, parameter editing, full DAG JSON editing, run cancellation, node inspection, and live state polling. Operation code is an allowlisted Python registry. Uploaded Python, shell commands, arbitrary URLs, and pickle deserialization are not accepted.

The console uses a spacious editorial layout, near-white surfaces, and restrained pastel accents, with an optional saved dark theme. Branding, CLI authentication (`CACHEMEIFYOUCAN_TOKEN`), and Prometheus metrics (`cachemeifyoucan_*`) use the project name consistently. After upgrading from the previous branding, re-enter your browser session token and update custom metric queries and CLI environment variables. For an existing PostgreSQL volume, set `POSTGRES_USER` and `POSTGRES_DB` to its existing role and database; changing these defaults does not migrate stored databases.

`make e2e` checks all seven console views, responsive layouts, and saved themes in desktop and mobile Chromium using isolated UI fixtures. Install the browser first with `cd frontend && npx playwright install chromium`. GitHub Actions runs builds, lint, race tests, scientific tests, live integration, and browser checks on pushes and pull requests.

Completed workflow targets are retained separately from the reusable cache, including with policy `none`. Open a run in Workflows and use **Saved outputs** to download verified Parquet files or remove them with confirmation. The run history stays intact. API equivalents are `GET /api/runs/{id}/outputs/{node}` and `DELETE /api/runs/{id}/outputs`.

`SCRATCH_BUDGET_BYTES` defaults to 2 GiB and bounds run-owned intermediate copies across concurrent runs. Crash leftovers count toward it; worker staging separately limits each output to 128 MiB. Cache index publication precedes object reclamation. Storage failures appear in Cache Explorer and health checks; repair storage and reapply the configuration before resuming.

`RESULT_BUDGET_BYTES` defaults to 1 GiB and is separate from `CACHE_BUDGET_BYTES`. New runs fail explicitly if their outputs do not fit; existing results are never automatically evicted. Result bytes count against this quota, including incomplete files left by a crash; metadata and active scratch do not. Older runs created before retention was added have no saved outputs and must be resubmitted. See [storage and deployment limits](docs/security.md).

Bundled workflows:

- **ML:** UCI handwritten digits → cleaning → train-only scaling → feature expansion → PCA → logistic regression → held-out evaluation. A changed model parameter preserves reusable preprocessing.
- **Numerical:** seeded matrices and eigenvalues; signals, filtering, FFT and integration; explicit finite-difference heat diffusion.
- **Particles:** seeded synthetic event generation → Awkward selection → invariant mass → histograms. Optional checksum-tracked CERN educational data import is documented in [datasets](docs/datasets.md). No CERN affiliation or endorsement is implied.

Each node records operation/version, inputs, normalized parameters, environment fingerprint, resource requirements, output format, and cache eligibility. Keys include upstream fingerprints. External dataset content hashes must be explicit inputs; library/source fingerprints also invalidate bundled data and operation changes. Non-cacheable ancestors make their downstream branch run-specific.

## Cache policies

`none`, `fifo`, `lru`, `lfu`, `cost`, `cost-per-byte`, `greedydual-size`, `dependency`, `predicted`, `adaptive`.

All use byte budgets and the same artifact semantics. Policy names are adaptations, not claims of exact replication of published algorithms. [Policy specification](docs/policies.md) defines retention scores, tie-breaking, prediction horizon, and caveats.

Adaptive caching starts from:

\[
U(i)=\frac{P(\mathrm{reuse})\max(0,T_{\mathrm{compute}}-T_{\mathrm{read}})}{\mathrm{bytes}(i)}.
\]

The implementation adds write cost, storage pressure and known queued references. A causal online logistic model is trained only on labels whose 32-lookup horizon has elapsed. Cold starts use an interpretable heuristic. Each admission, bypass, reuse, invalidation, and eviction has an explanation.

## Reproducible evaluation

```bash
.venv/bin/python -m benchmarks.run --mode real --policies none,lru,adaptive \
  --workload sweep --count 4 --repeats 3 --budget 2097152
.venv/bin/python -m benchmarks.run --mode simulation --policies none,lru,adaptive \
  --workload shift --count 100 --repeats 5 --budgets 65536,262144,1048576 \
  --output research/results/simulation.json
```

Real benchmarks execute scientific operations. The Go trace simulator reuses the policy implementations but uses **synthetic costs**, explicitly labeled simulation. Each comparison uses identical seeded traces; policy order is randomized between trials. Cold and warm traces are separate. JSON/CSV include raw trials, configuration, trace checksum, software and hardware metadata, worker environments, seed, and Git revision.

For an isolated two-worker campaign that leaves your development services untouched, run `.venv/bin/python scripts/campaign.py`. It runs every policy and workload at two capacities with three repeats, then separately labeled simulations. Raw files and service logs go to `research/results/release/`.

Measured wall time, task CPU, estimated avoided task time, and no-cache-relative savings are distinct. Confidence intervals are calculated from repeated trials. Adaptive caching is **not assumed to outperform** simpler policies. See [methodology](docs/methodology.md).

## Repository

| Directory | Purpose |
| --- | --- |
| `cmd/`, `internal/` | Go server, CLI, replay, DAGs, caching, scheduling, persistence |
| `workers/`, `proto/` | Approved scientific operations and Protobuf worker service |
| `frontend/` | React/Vite console, React Flow DAGs, Apache ECharts |
| `workflows/` | Reproducible workflow definitions |
| `benchmarks/` | Independent measurement and simulation CLI |
| `research/` | Paper source, generated results and figures |
| `infrastructure/`, `monitoring/` | Deployment, Prometheus, Grafana |
| `tests/`, `.github/workflows/` | Numerical, integration, browser tests and CI |
| `docs/` | Architecture, algorithms, datasets, security, implementation status |

## Contributing and citation

See [CONTRIBUTING.md](CONTRIBUTING.md) and [CITATION.cff](CITATION.cff). Source code is MIT licensed. Dataset licenses are separate. Research claims require raw reproducible evidence, including negative results.
