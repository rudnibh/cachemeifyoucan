"""Independent benchmark CLI. Real runs use the API; replay is explicitly simulated."""
from __future__ import annotations
import argparse
import concurrent.futures
import copy
import csv
import hashlib
import json
import os
from pathlib import Path
import platform
import random
import statistics
import subprocess
import time
import urllib.error
import urllib.request
import numpy as np
from scipy.stats import t
from workers.operations import fingerprint

POLICIES = ['none', 'fifo', 'lru', 'lfu', 'cost', 'cost-per-byte', 'greedydual-size', 'dependency', 'predicted', 'adaptive']
TERMINAL = {'completed', 'failed', 'cancelled', 'interrupted'}


class API:
    def __init__(self, url):
        self.url = url.rstrip('/')

    def call(self, path, method='GET', data=None):
        headers = {'Content-Type': 'application/json'}
        if os.getenv('BENCHMARK_KEY'):
            headers['X-Benchmark-Key'] = os.environ['BENCHMARK_KEY']
        if os.getenv('CACHEMEIFYOUCAN_TOKEN'):
            headers['Authorization'] = 'Bearer ' + os.environ['CACHEMEIFYOUCAN_TOKEN']
        request = urllib.request.Request(self.url + '/api/' + path, data=json.dumps(data).encode() if data is not None else None, method=method, headers=headers)
        try:
            with urllib.request.urlopen(request, timeout=30) as response:
                return json.load(response)
        except urllib.error.HTTPError as error:
            raise RuntimeError(error.read().decode()) from error

    def run(self, workflow):
        run_id = self.call('runs', 'POST', workflow)['id']
        for _ in range(18000):
            result = self.call('runs/' + run_id)
            if result['state'] in TERMINAL:
                if result['state'] != 'completed':
                    raise RuntimeError(f"run {run_id}: {result.get('error')}")
                return result
            time.sleep(.05)
        self.call('runs/' + run_id + '/cancel', 'POST')
        raise TimeoutError('workflow timed out')


def trace_workflows(kind, count, seed, size):
    rng = random.Random(seed)
    template = json.loads(Path('workflows/ml.json').read_text())
    result = []
    for i in range(count):
        w = copy.deepcopy(template)
        w['version'] = i + 1
        if kind in ('sweep', 'concurrent'):
            w['nodes'][5]['parameters']['c'] = 10**(-2 + 4 * i / max(1, count - 1))
        elif kind == 'random':
            w['nodes'][0]['parameters']['seed'] = rng.randrange(10000)
            w['nodes'][5]['parameters']['c'] = rng.uniform(.1, 5)
        elif kind == 'bursty':
            w['nodes'][0]['parameters']['seed'] = seed + i // 4
        elif kind == 'shift':
            w['nodes'][0]['parameters']['seed'] = seed + (0 if i < count // 2 else i % 3 + 1)
        elif kind in ('large-cheap', 'small-expensive'):
            w = json.loads(Path('workflows/numerical.json').read_text())
            if kind == 'large-cheap':
                w['nodes'] = [w['nodes'][2]]
                w['nodes'][0]['parameters'].update(n=min(262144, max(128, size * 4096)), seed=seed + i % 3)
                w['targets'] = ['signal']
            else:
                w['nodes'] = [w['nodes'][-1]]
                w['nodes'][0]['parameters'].update(n=32, steps=min(2000, size * 100), seed=seed + i % 3)
                w['targets'] = ['heat']
        result.append(w)
    return result


def synthetic_trace(kind, count, seed, size):
    rng = random.Random(seed)
    events = []
    for i in range(count * 20):
        if kind == 'random':
            k = rng.randrange(100)
        elif kind == 'shift':
            k = rng.randrange(8) + (0 if i < count * 10 else 30)
        elif kind == 'bursty':
            k = (i // 10) % 20
        else:
            k = i % 8
        large = kind == 'large-cheap' or k % 3 == 0
        events.append(dict(key=str(k), size=size * (65536 if large else 1024), compute_seconds=.002 if large else .2 + k * .01,
                           read_seconds=.001 if large else .0001, write_seconds=.002 if large else .0002, queued_references=0))
    return events


def real_trial(api, trace, policy, budget, simultaneous):
    api.call('cache', 'PUT', {'policy': policy, 'budget_bytes': budget})
    api.call('cache', 'DELETE')
    rows = []
    for phase in ('cold', 'warm'):
        before = api.call('cache')['stats']
        start = time.perf_counter()
        if simultaneous:
            with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
                runs = list(pool.map(api.run, trace))
        else:
            runs = [api.run(w) for w in trace]
        elapsed = time.perf_counter() - start
        snap = api.call('cache')
        stats = {k: snap['stats'][k] - before[k] for k in before}
        tasks = [v for run in runs for v in run['tasks'].values()]
        hits = sum(t['state'] == 'cache_hit' for t in tasks)
        computed = sum(t['state'] == 'computed' for t in tasks)
        hit_bytes = sum(t['size'] for t in tasks if t['state'] == 'cache_hit')
        requested_bytes = sum(t['size'] for t in tasks)
        latencies = [r['duration_seconds'] for r in runs]
        rows.append(dict(kind='measured', phase=phase, policy=policy, budget_bytes=budget, duration_seconds=elapsed,
                         cpu_seconds=sum(t['cpu_seconds'] for t in tasks), recomputation_seconds=sum(t['compute_seconds'] for t in tasks),
                         cache_hits=hits, cache_misses=computed, hit_rate=hits / max(1, hits + computed), byte_hit_rate=hit_bytes / max(1, requested_bytes),
                         computations_skipped=sum(t['state'] in ('cache_hit', 'skipped') for t in tasks), storage_bytes=snap['used_bytes'],
                         cache_read_seconds=stats['read_seconds'], cache_write_seconds=stats['write_seconds'], evictions=stats['evictions'],
                         prediction_seconds=stats['prediction_seconds'], estimated_saved_seconds=sum(t['estimated_saved_seconds'] for t in tasks),
                         throughput_per_second=len(runs) / elapsed, median_seconds=statistics.median(latencies), p95_seconds=float(np.percentile(latencies, 95)),
                         run_ids=[r['id'] for r in runs]))
    return rows


def summarize(rows):
    groups = {}
    for row in rows:
        groups.setdefault((row['policy'], row.get('phase', 'trace'), row['budget_bytes']), []).append(row)
    output = []
    for (policy, phase, budget), samples in groups.items():
        result = {'policy': policy, 'phase': phase, 'budget_bytes': budget, 'n': len(samples)}
        for key in samples[0]:
            if key in ('budget_bytes', 'repeat') or not isinstance(samples[0][key], (float, int)):
                continue
            values = [sample[key] for sample in samples]
            mean = statistics.mean(values)
            margin = float(t.ppf(.975, len(values)-1))*statistics.stdev(values)/len(values)**.5 if len(values)>1 else None
            result[key] = {'mean': mean, 'ci95_low': mean-margin if margin is not None else None, 'ci95_high': mean+margin if margin is not None else None}
        output.append(result)
    baseline = {(x['phase'], x['budget_bytes']): x['duration_seconds']['mean'] for x in output if x['policy'] == 'none'}
    for row in output:
        base = baseline.get((row['phase'], row['budget_bytes']))
        row['speedup_vs_none'] = base / row['duration_seconds']['mean'] if base is not None and row['duration_seconds']['mean'] else None
        row['measured_wall_seconds_saved_vs_none'] = base-row['duration_seconds']['mean'] if base is not None and rows[0]['kind'] == 'measured' else None
    return output


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--url', default='http://127.0.0.1:8080')
    parser.add_argument('--mode', choices=['real', 'simulation'], default='real')
    parser.add_argument('--policies', default=','.join(POLICIES))
    parser.add_argument('--budget', type=int, default=2 << 20)
    parser.add_argument('--budgets', help='comma-separated byte budgets; overrides --budget')
    parser.add_argument('--repeats', type=int, default=3)
    parser.add_argument('--count', type=int, default=4)
    parser.add_argument('--seed', type=int, default=42)
    parser.add_argument('--size', type=int, default=16)
    parser.add_argument('--workload', choices=['repeated', 'sweep', 'random', 'bursty', 'shift', 'large-cheap', 'small-expensive', 'concurrent'], default='sweep')
    parser.add_argument('--output', default='research/results/latest.json')
    args = parser.parse_args()
    policies = args.policies.split(',')
    budgets = list(map(int, args.budgets.split(','))) if args.budgets else [args.budget]
    if not set(policies) <= set(POLICIES) or args.repeats < 2 or args.count < 2 or min(budgets) < 0:
        parser.error('invalid policies, repetitions, count or budgets')
    trace = trace_workflows(args.workload, args.count, args.seed, args.size) if args.mode == 'real' else synthetic_trace(args.workload, args.count, args.seed, args.size)
    api = API(args.url)
    state = api.call('state') if args.mode == 'real' else None
    rows = []
    original = state['cache'] if state else None
    try:
        for repeat in range(args.repeats):
            order = policies.copy()
            random.Random(args.seed + repeat).shuffle(order)
            for budget in budgets:
                for policy in order:
                    if args.mode == 'real':
                        trial = real_trial(api, trace, policy, budget, args.workload == 'concurrent')
                    else:
                        command = [os.getenv('REPLAY_BIN', 'bin/replay')]
                        result = subprocess.run(command, input=json.dumps({'policy': policy, 'budget': budget, 'events': trace}), text=True, capture_output=True, check=True)
                        trial = [json.loads(result.stdout)]
                    for row in trial:
                        row['repeat'] = repeat
                    rows.extend(trial)
    finally:
        if original:
            api.call('cache', 'PUT', {'policy': original['policy'], 'budget_bytes': original['budget_bytes']})
    git = subprocess.run(['git', 'rev-parse', 'HEAD'], capture_output=True, text=True)
    env, provenance = fingerprint()
    result = {'schema_version': 1, 'kind': 'measured' if args.mode == 'real' else 'simulation', 'config': vars(args),
              'trace': trace, 'trace_sha256': hashlib.sha256(json.dumps(trace, sort_keys=True).encode()).hexdigest(),
              'hardware': {'platform': platform.platform(), 'machine': platform.machine(), 'cpu': platform.processor(), 'logical_cpus': os.cpu_count()},
              'software': provenance, 'environment': env, 'git_commit': git.stdout.strip() or os.getenv('GIT_COMMIT', 'unknown'),
              'engine_git_commit': os.getenv('CAMPAIGN_ENGINE_COMMIT') if state else None,
              'workers': state['workers'] if state else [], 'rows': rows, 'summary': summarize(rows),
              'methodology': 'Identical trace per policy; randomized policy order; cold starts empty, warm repeats the entire trace; 95% Student-t intervals across independent cache resets. OS page cache is not flushed. No future trace is supplied to the predictor.'}
    path = Path(args.output)
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = path.with_suffix('.tmp')
    temporary.write_text(json.dumps(result, indent=2)+'\n')
    temporary.replace(path)
    with path.with_suffix('.csv').open('w') as stream:
        writer = csv.DictWriter(stream, fieldnames=sorted(set().union(*(row.keys() for row in rows))))
        writer.writeheader()
        writer.writerows(rows)
    print(f"{result['kind']}: {len(rows)} trials saved to {path}")


if __name__ == '__main__':
    main()
