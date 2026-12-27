<p align="center">
  <img src="docs/assets/banner.svg" alt="cachemeifyoucan — Compute once. Experiment freely." width="1200">
</p>

<p align="center">
  <a href="https://github.com/rudnibh/cachemeifyoucan/actions/workflows/ci.yml"><img src="https://github.com/rudnibh/cachemeifyoucan/actions/workflows/ci.yml/badge.svg" alt="Build and verification status"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-687c70?style=flat" alt="MIT license"></a>
  <img src="https://img.shields.io/badge/status-experimental-9180a6?style=flat" alt="Experimental research software">
</p>

<p align="center">
  <strong>A scientific workspace that remembers useful results, so you can reuse unchanged work.</strong>
</p>

<p align="center">
  <a href="#the-idea-in-one-minute">The idea</a> ·
  <a href="#get-started">Get started</a> ·
  <a href="#your-first-experiment">First experiment</a> ·
  <a href="#does-it-actually-help">The evidence</a> ·
  <a href="#explore-further">Documentation</a>
</p>

---

## The idea in one minute

Imagine you are teaching a computer to recognize handwritten numbers. Before trying a model, you have to load the examples, clean them, and prepare them for learning.

Now you change one setting in the model. The original examples and their preparation are still the same. Repeating all of that work may be unnecessary.

**cachemeifyoucan saves useful results from earlier steps and checks whether it can safely reuse them.** You can see which steps ran, which results were reused, how much storage they used, and whether the whole experiment actually became faster.

A **cache** is the space used to keep those reusable results. A **workflow** is the sequence of steps that turns your inputs into an answer.

```mermaid
flowchart LR
    A[Load and prepare data] --> B[Save the prepared result]
    B --> C[Train a model]
    B --> D[Try a different model setting]
    C --> E[Check the result]
    D --> F[Compare the new result]
    classDef saved fill:#e2eee4,stroke:#9fbaa6,color:#263a2f
    classDef experiment fill:#e9e1f3,stroke:#b6a0cc,color:#40334e
    class B saved
    class C,D experiment
```

The saved preparation can serve both experiments **while it is still available and the relevant inputs, code, and environment match**. Changed steps are recalculated.

This is experimental research software for a trusted local machine or private deployment. It runs real calculations, but it does not promise that caching—or its adaptive policy—will always be faster.

## A workspace you can inspect

![The overview, with navigation, experiment history, reuse information, and starter workflows](docs/assets/overview.png)

<sub>Actual interface captured by the browser tests, shown with an empty test workspace. The screenshot is an interface preview, not benchmark evidence.</sub>

<details>
<summary><strong>See the workflow editor</strong></summary>

![The workflow editor showing connected processing steps and a panel for inspecting a step's parameters](docs/assets/workflows.png)

Choose a bundled workflow, change a setting, inspect the connected steps, and follow its execution. The interface also supports a saved dark theme and smaller screens.

</details>

| In the sidebar | What you can do there |
| --- | --- |
| **Overview** | See recent experiments, reuse, storage, and available workers. |
| **Workflows** | Choose an example, change its settings, run it, inspect each step, and download saved outputs. |
| **Experiments** | Review runs and compare their execution. |
| **Cache** | Inspect reusable files and the decisions to keep, replace, or bypass them. |
| **Benchmarks** | Compare caching strategies using repeated measurements. |
| **System** | Check the worker processes that perform calculations. |
| **Research** | Read the approach, data sources, measurement method, and limitations. |

## Get started

You do not need a GPU, an API key, or a paid service. The bundled examples work offline after the initial software downloads. The optional CERN import needs Internet access unless you provide a local file.

The commands below use a Linux-style terminal; WSL2 provides one on Windows. Hosted verification runs on Linux.

### Option A · Run with Docker

Use this if you want the application and its supporting services packaged together. Install Git and Docker with **Compose v2** first.

**1. Download the project and create your settings file.**

```bash
git clone https://github.com/rudnibh/cachemeifyoucan.git
cd cachemeifyoucan
cp .env.example .env
```

**2. Open `.env` in a text editor.** Replace the example values for `POSTGRES_PASSWORD` and `GRAFANA_PASSWORD` with passwords of your choice. The first protects the experiment database; the second is for the optional monitoring dashboard.

**3. Build and start the application.** The first build downloads its dependencies and can take several minutes.

```bash
docker compose up --build -d --wait
```

Open **[localhost:8080](http://localhost:8080)** in your browser. Docker starts the application, two calculation workers, the history database, and a temporary status store.

To stop it while keeping its stored data:

```bash
docker compose stop
```

<details>
<summary><strong>Option B · Run directly on your machine</strong></summary>

Install **Git, Make, Go 1.24+, Python 3.12–3.14, Node.js 22, and uv**. Node 22 is the tested choice for browser automation. This route uses local files for experiment history, so PostgreSQL and Redis are not required.

```bash
git clone https://github.com/rudnibh/cachemeifyoucan.git
cd cachemeifyoucan
make setup
make dev
```

Open **[localhost:8080](http://localhost:8080)**. Leave the terminal running; Ctrl+C stops the application's services. Data stays in `var/`.

`make setup` installs pinned dependencies and builds the application. After changing source code, use `make build` to rebuild it. For frontend development with automatic refresh, run `npm --prefix frontend run dev` in a second terminal.

Python dependencies, including their dependencies, are pinned and checksum-checked using [requirements.lock](workers/requirements.lock). See [Contributing](CONTRIBUTING.md) for development checks.

</details>

## Your first experiment

1. Open **Overview** and choose **Guided demo**.
2. The first run prepares handwritten-digit data, trains a model, and checks its predictions.
3. The demo changes one model setting and runs again. It reuses a saved preparation result, then recalculates the model and its evaluation.
4. Inspect the steps in **Workflows**. You should see a mix of work performed, a saved result reused, and earlier steps skipped because their work is already represented by that saved result.
5. Open **Saved outputs** to download the final data file. Use **Benchmarks** when you want a controlled comparison of caching strategies.

The guided demo clears the reusable cache to make the first run start fresh. It keeps experiment history and previously saved final outputs.

<details>
<summary><strong>Prefer the terminal?</strong></summary>

With a native development server already running, open a second terminal in the project folder:

```bash
make demo
```

This performs the two real runs and starts a small policy comparison. You can inspect it in **Benchmarks**.

Run individual examples or inspect the engine directly:

```bash
bin/cachectl run workflows/ml.json
bin/cachectl runs
bin/cachectl cache
```

The CLI prints structured results. Other programs can use the [HTTP API](docs/api.md).

</details>

## What can you experiment with?

| Example | In everyday language | What it demonstrates |
| --- | --- | --- |
| **Handwritten digits** | Train a small model to recognize numbers in images. | Reuse data preparation while trying different model settings. |
| **Numerical calculations** | Work with matrices, signals, waves, and a simple heat simulation. | Compare calculations with different output sizes and computation costs. |
| **Particle events** | Filter example events and summarize properties of pairs of particles. | Reuse stages of a scientific analysis pipeline. |

The particle example uses **synthetic data by default**. There is also an optional importer for a CERN Open Data educational dataset. [Dataset documentation](docs/datasets.md) explains the sources, licenses, checksums, and a recorded live import. This project is not affiliated with CERN or CMS.

You can edit workflow settings and connections. Calculations come from the project's approved Python operations; the application does not run arbitrary uploaded scripts.

## How does reuse stay correct?

Each step has a **fingerprint**: an identifier based on the operation, its version, settings, input steps, and scientific software environment. If those relevant details change, the step gets a different identity. Dataset content and operation source are included in the supported fingerprinting rules.

Before reusing a file, the engine checks its **checksum**—a value calculated from the file's contents—to detect missing or altered data. A damaged cached result is rejected and can be recalculated.

This works with the supported deterministic operations: the same declared inputs and environment should give the same result. A step marked non-cacheable also prevents its dependent results from being reused across runs.

The engine can sometimes skip several earlier steps by finding one later result that already contains their work. If two experiments need the same computation simultaneously, it coordinates them to reduce duplicate work.

The [architecture guide](docs/architecture.md) explains these rules and their boundaries in detail.

## What happens when the cache fills up?

The cache has a storage limit. A **policy** is the rule for deciding which results are worth keeping when space is tight. An **eviction** means removing a reusable result to make room; it does not mean deleting a separately saved final output.

| Policy | Its basic idea |
| --- | --- |
| `none` | Keep no reusable intermediate results. This provides the no-cache comparison. |
| `fifo` | Remove the result that arrived earliest. |
| `lru` | Remove the result that has gone longest without being used. |
| `lfu` | Prefer results that have been used more often. |
| `cost` | Prefer results that took longer to compute. |
| `cost-per-byte` | Prefer more computation saved for each byte stored. |
| `greedydual-size` | Balance computation cost and size while aging stored priorities. |
| `dependency` | Favor results needed by currently submitted work. |
| `predicted` | Estimate reuse from observed history and current work. |
| `adaptive` | Balance estimated reuse, computation saved, reading/writing cost, and storage space. |

The adaptive policy learns from past observations as they mature. It does not receive future workload answers. Before enough observations exist, it uses a simpler starting rule.

These are documented implementations and adaptations. **More complicated does not automatically mean better.** Small calculations, slow storage, and prediction overhead can make caching less useful. The exact formulas and limitations are in the [policy specification](docs/policies.md).

## Where do my results go?

There are three separate storage areas:

| Area | Think of it as… | Default limit | What happens to it? |
| --- | --- | ---: | --- |
| **Reusable cache** | A shelf of useful intermediate work | 64 MiB | Entries can be replaced by the policy or cleared explicitly. |
| **Run scratch** | A working desk for an active calculation | 2 GiB | Run-owned temporary files are cleaned up after execution; crash leftovers still count after restart. |
| **Saved outputs** | A folder of finished answers | 1 GiB | Kept until you explicitly delete them, even if the cache is cleared. |

MiB and GiB are units of storage, roughly comparable to MB and GB. These budgets are separate; metadata, logs, imported datasets, and worker staging need additional space.

Even with caching turned off, requested final outputs are saved. Download them from **Workflows → Saved outputs** as Parquet files, a format for structured scientific data. Deleting saved outputs preserves run history. If their storage quota fills, new result publication fails explicitly; old results are not silently removed.

Settings are `CACHE_BUDGET_BYTES`, `SCRATCH_BUDGET_BYTES`, and `RESULT_BUDGET_BYTES`. For backups, storage errors, or interrupted runs, see [operating and recovery procedures](docs/operations.md).

## Does it actually help?

That depends on the workload. The project includes tools to measure the answer rather than assuming a speedup.

| Evidence | What it tells you |
| --- | --- |
| **Real execution** | Actual scientific calculations, file access, worker communication, and end-to-end elapsed time. |
| **Simulation** | What policy decisions look like for a synthetic sequence of requests with assigned costs. It is not a measurement of the scientific application. |
| **Correctness tests** | Whether reuse, cancellation, corruption detection, recovery, and other behaviors work as expected. Passing these does not establish performance superiority. |

Each comparison gives policies the same requests and storage budget. Trials are repeated, policy order is shuffled, and the exports preserve individual measurements as well as averages. A **cold** trial starts with an empty cache; a **warm** trial repeats the same requests with saved entries still available. Cold trials can still reuse work later within that same trial.

The reports include uncertainty intervals because one fast run is not enough to establish a reliable difference. Estimated computation avoided is also kept separate from time actually saved on the clock. Short local traces do not establish production scalability or long-term prediction quality.

Current verification and research progress are recorded in [implementation status](docs/status.md). Full procedures and measurement limitations are in [evaluation methodology](docs/methodology.md).

<details>
<summary><strong>Run a comparison or reproduce the research</strong></summary>

For a small real comparison, use a dedicated idle native development instance:

```bash
make benchmark-quick
make figures
```

Benchmarks change cache settings and clear reusable entries. Saved final outputs remain separate. The API-managed benchmark in the UI reserves the engine while it runs; the standalone CLI requires a dedicated instance.

For a separate two-worker campaign that leaves your development services alone:

```bash
.venv/bin/python scripts/campaign.py --output research/results/my-campaign
```

It runs all ten policies, eight workload labels, two budgets, and three repeats, followed by simulations. Allow substantial time for the real computations. Choose a new output directory for each campaign; existing evidence is protected from overwrite.

To validate and turn that completed campaign into tables and a figure:

```bash
.venv/bin/python -m scripts.report --input research/results/my-campaign
.venv/bin/python scripts/figures.py \
  --input research/results/my-campaign/real-sweep.json
make paper
```

`make paper` needs `pdflatex`. `make report` regenerates the project's published campaign report when its data are present. JSON/CSV exports include raw trials, workflow traces, software information, and source revisions. A failed or incomplete campaign is not a finished research result.

</details>

## A few useful words

| Term | Meaning here |
| --- | --- |
| **Node / step** | One operation, such as preparing data or training a model. |
| **DAG** | The map of which steps depend on which others, without loops. It is how the workflow is represented. |
| **Worker** | A Python process that carries out a calculation. |
| **Orchestrator** | The coordinator that decides what needs to run and assigns work. |
| **Artifact** | A data file produced by a step. |
| **Cache hit / miss** | A usable saved result was found / a usable saved result was not found. |
| **Provenance** | The record of where data and results came from and how they were produced. |
| **Benchmark** | A controlled comparison that measures behavior or performance. |

## For developers

<details>
<summary><strong>Technology, checks, and repository map</strong></summary>

| Part | Technology and responsibility |
| --- | --- |
| Coordinator | Go: workflow validation, scheduling, caching, persistence, and an HTTP API. |
| Scientific workers | Python: NumPy, SciPy, scikit-learn, Arrow/Parquet, Awkward, and Uproot. |
| Browser interface | React, TypeScript, Vite, Tailwind, React Flow for workflow diagrams, and ECharts for charts. |
| Worker communication | gRPC/Protobuf: structured messages between the coordinator and workers. |
| History | PostgreSQL in Docker; a local file journal in native development. |
| Temporary status | Redis in Docker. Durable experiment records do not depend on Redis. |
| Monitoring | Optional Prometheus metrics and Grafana dashboards. |

```bash
make build        # Build the Go programs and browser interface
make test         # Go race tests and Python tests
make lint         # Formatting, Go vet, Ruff, and TypeScript checks
make integration  # Exercise the real API and scientific workers
make e2e          # Desktop/mobile browser tests
```

Install the browser for local UI tests with `cd frontend && npx playwright install chromium`. Hosted CI also tests Firefox and WebKit, builds and exercises the Compose deployment, and compiles the paper. Published reports are checked against their raw measurements.

| Directory | Contents |
| --- | --- |
| `cmd/`, `internal/` | Go entry points and engine implementation. |
| `workers/`, `proto/` | Scientific operations and worker protocol. |
| `frontend/` | Browser interface and UI tests. |
| `workflows/` | Ready-to-run workflow definitions. |
| `benchmarks/`, `research/` | Measurement tools, evidence, figures, and paper. |
| `infrastructure/`, `monitoring/` | Container configuration and observability. |
| `tests/`, `.github/workflows/` | Python tests and automated verification. |
| `docs/` | Explanations, specifications, and operating guides. |

API clients can start with the [HTTP guide](docs/api.md) or [OpenAPI specification](api/openapi.json). When a bearer token is configured, set it in the UI's **Connection settings** or use `CACHEMEIFYOUCAN_TOKEN` for the CLI. Metrics use the `cachemeifyoucan_*` prefix.

To enable optional monitoring in Docker:

```bash
docker compose --profile monitoring up -d
```

For an existing PostgreSQL volume, keep its original database name and user in `POSTGRES_DB` and `POSTGRES_USER`. Changing these settings does not migrate an existing database. Never remove a data volume merely to resolve a configuration mismatch.

</details>

## Explore further

| If you want to… | Start here |
| --- | --- |
| Understand how the pieces fit together | [Architecture and data lifecycle](docs/architecture.md) |
| See exactly how policies decide | [Policy specification](docs/policies.md) |
| Check data sources and licenses | [Datasets and provenance](docs/datasets.md) |
| Understand the measurements | [Evaluation methodology](docs/methodology.md) |
| Connect another program | [API guide](docs/api.md) |
| Back up, recover, or troubleshoot storage | [Operations guide](docs/operations.md) |
| Understand deployment boundaries | [Security and deployment limits](docs/security.md) |
| See what has actually been verified | [Implementation status](docs/status.md) |

One coordinator owns each shared local data volume. Multi-tenant public hosting, multiple coordinators on one volume, and S3 storage are outside the current architecture. Keep the application and workers on a trusted machine or private network.

---

Contributions are welcome: read [CONTRIBUTING.md](CONTRIBUTING.md). If you use the project in research, see [CITATION.cff](CITATION.cff). The source is released under the [MIT license](LICENSE); datasets retain their own licenses.
