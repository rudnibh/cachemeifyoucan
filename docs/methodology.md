# Evaluation methodology

There is no published benchmark campaign yet. Integration tests demonstrate correctness, not performance superiority. [benchmarks/run.py](../benchmarks/run.py) produces real measurements; [cmd/replay](../cmd/replay) produces explicitly labeled simulation.

## Real trials

Use a dedicated instance and data directory, with no interactive users or competing campaigns. The runner changes the cache policy/budget and clears cache contents. On normal exit, its cleanup restores the previous configuration, not the previous artifacts. The standalone CLI does not reserve the instance.

API-managed benchmarks atomically reserve an idle instance against run submissions and cache changes. A private child-process key is separate from the public benchmark ID. Ordinary artifact downloads are blocked during a reservation because they update cache recency, predictor state and statistics; snapshots, retained-output downloads and cancellation remain available. Control requests are serialized through admission, while scientific runs still execute concurrently after submission. On completion, failure, cancellation or graceful server shutdown, the server drains submitted runs and restores the original policy/budget before releasing admission. Cancellation terminates the child process group, including replay subprocesses. Expired ownership keys are rejected. Restoration errors mark the benchmark failed; terminal metadata writes are retried, with persistent failure exposed in a process-local fallback. Startup marks unfinished benchmarks interrupted and restores the newest recorded original configuration when available. Older records lacking restoration metadata use startup configuration. See [operations](operations.md) for recovery limits.

```bash
.venv/bin/python -m benchmarks.run --mode real \
  --policies none,lru,adaptive --workload sweep --count 4 --repeats 3 \
  --budget 2097152 --output research/results/sweep.json
```

Each policy/budget/repeat starts with a cleared cache and predictor. It executes the complete trace once as `cold`, then again as `warm` without clearing. Cold means initially empty, not that every task misses: reuse within the first trace is possible. Policy order is randomized per repeat using the seed. Every policy sees the same generated trace. Budget order is not randomized. The concurrent workload submits at most four runs at once, still constrained by available workers.

Saved target outputs accumulate independently of the cache budget, including for `none`. Provision `RESULT_BUDGET_BYTES` for the whole campaign or explicitly remove campaign-owned outputs between trials. Do not clear another user's data. Insufficient output space fails runs instead of silently discarding results.

## What the measurements mean

| Measurement | Interpretation |
| --- | --- |
| Duration | End-to-end phase wall time, including submission/polling and retained-output storage. |
| Task CPU | Scientific child-process CPU; excludes orchestration and process startup. |
| Computation time | Worker operation and Parquet output time. |
| Hit rate | Cache-hit tasks divided by cache-hit plus computed tasks; skipped ancestors are excluded. |
| Byte hit rate | Hit-task bytes divided by total recorded task-output bytes. |
| Estimated saved seconds | Previous computation cost of hit nodes; not measured wall-time savings and not inferred cost of skipped ancestors. |
| Latency percentiles | Median and p95 of run durations within a phase. |
| Prediction seconds | Partially instrumented scoring overhead, not total model CPU; see [policies](policies.md). |

Summaries group by policy, phase and budget. They report arithmetic means and Student-t 95% confidence intervals with `n − 1` degrees of freedom. A single sample has no interval. The no-cache comparison uses the baseline mean for the same phase and budget: speedup is baseline mean divided by policy mean. Without that baseline it is null. Slowdowns and negative savings must remain visible. These are not paired speedup confidence intervals, and a small repeat count does not establish statistical significance.

## Reproducibility and limits

JSON includes raw trials, actual trace and its checksum, seeds, configuration, Git revision, software/hardware metadata and worker fingerprints; CSV contains trial rows. Preserve both alongside logs and any failures. Record external load and storage/device details when publishing results. Numerical equivalence should be checked independently of speed.

The runner does not flush OS page caches or isolate CPU frequency, thermal conditions, background activity or disk contention. A seeded trace is repeated rather than independently sampled on every trial. Retention I/O is included in real runtime. Predictor timing is incomplete. Report these limitations rather than interpreting small differences as general wins.

Simulation shares policy logic but uses synthetic sizes, costs and an event clock. It does not execute Python/gRPC, real CAS I/O, content deduplication or retained-output writes. Repeating a deterministic replay is not evidence of real-runtime uncertainty. Keep simulated and measured results separate.

[scripts/figures.py](../scripts/figures.py) plots existing summaries only; it does not manufacture missing trials. Publish raw evidence before research claims, including cases where adaptive caching loses.
