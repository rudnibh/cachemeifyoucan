# Cache policy specification

This describes the current implementation, not exact reproductions of published algorithms. The authoritative code is [policy.go](../internal/cache/policy.go) and [store.go](../internal/cache/store.go).

## Shared behavior

All policies use the same verified, content-addressed Parquet store. The budget counts unique artifact bytes, not metadata, scratch or [retained outputs](security.md). Oversized artifacts are bypassed. When space is required, the lowest retention score is evicted; lexicographic key order breaks score ties. Multiple keys can share one content blob, so evicting one key does not necessarily free bytes.

Let `C` be measured computation seconds, `R` read seconds, `W` write seconds, `B = max(1, artifact bytes)`, `q` queued references, `a` nonnegative seconds since access, and `p` predicted reuse probability. Storage pressure is current unique cache bytes divided by the budget (zero when the budget is zero).

| Policy ID | Retention score / behavior |
| --- | --- |
| `none` | Never admits artifacts. Completed target outputs are still retained separately. |
| `fifo` | Creation timestamp. |
| `lru` | Last-access timestamp. |
| `lfu` | Frequency, initialized to one on insertion and incremented on hits. |
| `cost` | `C` |
| `cost-per-byte` | `C / B` |
| `greedydual-size` | Priority initialized to `inflation + C / B`, refreshed on hits; eviction advances inflation to the victim's priority. |
| `dependency` | `q + 1 / (1 + a)` |
| `predicted` | `p` |
| `adaptive` | `p × max(0, C − R − W × pressure) / B × (1 + log(1 + q))` |

Adaptive admission additionally requires `C > R + W × pressure`. If admission needs eviction, an incoming score strictly below the minimum resident score is bypassed. Other policies admit artifacts that fit the budget.

New entries initially use zero read cost and an estimated write cost of `bytes / 250,000,000` seconds; actual write time replaces the estimate after writing. Read time uses an exponentially weighted update, `0.8 × previous + 0.2 × observed`. Computation cost is the recorded execution measurement, not a rolling compute estimator. Read timing covers the file read, not the entire integrity/persistence path.

## Online prediction

Features are `[1, min(5, log(1 + frequency)), 1 / (1 + a / 30), min(5, q)]`. Queued references count node keys in submitted, unfinished workflows; they are not an oracle for future executions.

Each observation stores a feature snapshot. Its label matures after 32 subsequent observations and is positive if the same key was observed again within that horizon. Logistic weights update with learning rate `0.03` and shrinkage `0.001`. The sigmoid input is clipped to `[-30, 30]`. Before 32 labels mature, prediction uses:

`min(0.95, 0.15 + 0.12 × log(1 + frequency) + 0.4 / (1 + a / 30) + 0.1 × q)`.

This is causal with respect to observations, but not an unbiased workload sample: lazy target hits skip ancestors, and skipped nodes are not observed. Cache downloads also perform reads and affect counters/model observations. Corrupt reads are invalidated rather than treated as ordinary successful observations.

## Reset and measurement limits

Clearing the cache resets entries, counters, model, inflation and decision journal. Changing policy/budget does not itself reset the model. Cache entries persist across restarts; predictor state and the decision journal are process-local.

The prediction-time metric covers selected admission/scoring and eviction scans, not all predictor work. Training, snapshot scoring and other untimed comparisons mean it must not be presented as total predictor CPU overhead. No superiority claim is supported until a [repeated evaluation](methodology.md) is performed.
