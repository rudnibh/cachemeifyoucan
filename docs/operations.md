# Operating and recovering a local deployment

Use one orchestrator per artifact volume. A filesystem lock enforces this. Workers must share the volume and scientific environment; do not expose their plaintext gRPC ports publicly. The Compose stack supplies PostgreSQL, Redis and two workers; native development uses a file journal.

## Storage accounting

| Setting | Default | Coverage |
| --- | --- | --- |
| `CACHE_BUDGET_BYTES` | 64 MiB | Deduplicated reusable objects referenced by the cache index. |
| `RESULT_BUDGET_BYTES` | 1 GiB | Saved target files, including unpublished crash leftovers. |
| `SCRATCH_BUDGET_BYTES` | 2 GiB | Run-owned intermediate copies and startup leftovers in `runs/`. |

These quotas do not cover metadata, imported datasets, logs or process memory. Workers enforce 128 MiB per staging output and a CPU limit; container limits bound aggregate process memory. Provision disk space for all three budgets plus worker staging and operational overhead. A successful run can still fail retained-output publication if that independent quota is full.

Scratch writes reserve space before writing, including concurrent branches/runs. Cleanup releases reservations only after files are removed. Restart counts leftover run files; it does not silently erase them. Stop the deployment before inspecting/removing obsolete scratch evidence, then restart to recount usage. Never remove active run or staging files.

## Cache storage faults

The cache publishes its updated index before reclaiming unreferenced objects. If publication fails, objects referenced by the previous index remain recoverable. Startup removes unreferenced content-addressed objects and interrupted atomic-write temporary files after a successful publication. It rejects malformed index entries instead of trusting their paths.

A storage error is exposed in `/api/cache`, Cache Explorer and `/api/health` (503). Further cache writes fail explicitly and hits are not served while the store is faulted. Fix permissions, capacity or the underlying device first. Reapply the intended policy/budget through `PUT /api/cache` to retry publication and collection. Alternatively restart after repair to load the last published index. Cache configuration may have changed in memory during a failed operation; inspect it before retrying. Back up the metadata and index before manual recovery.

## Shutdown and restart

Ctrl+C or SIGTERM triggers graceful shutdown. A running benchmark is cancelled, its child process group is terminated, submitted runs drain, and original cache configuration is restored. Regular active runs are cancelled by engine shutdown. A hard kill cannot provide these guarantees.

After restart, previously active runs become `interrupted`; resubmit to reuse verified cached stages. Active benchmark records become `interrupted`, and the newest recorded original policy/budget is restored when available. The old child key is never reinstated. Older records without restoration metadata use startup configuration. Existing result files remain downloadable after restart.

If terminal metadata writes fail, benchmark cleanup retries them three times and logs persistent failure. The current process shows an explicit failed fallback record; export it before restarting. No system can promise durable records when its metadata store rejects writes.

## Validation and backup

`make test lint integration e2e` covers the native system. The hosted deployment job builds actual images and verifies PostgreSQL-backed ML execution, two healthy workers, reuse and API restart. The paper job compiles the LaTeX source. Run `scripts/campaign.py` for isolated benchmark evidence; it never attaches to an existing development service.

Stop API/workers together for a consistent file-volume backup. Preserve the PostgreSQL database (or `metadata/` file journal), `cache/index.json` and objects, `results/`, imported `datasets/`, and configuration separately from secrets. Restore into a new private volume and verify checksums before resuming experiments. Redis snapshots are disposable.
