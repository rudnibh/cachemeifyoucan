"""Validate a completed campaign and publish tables from its recorded trials."""
import argparse
from collections import Counter
import hashlib
import json
import math
from pathlib import Path
import sys


def equivalent(left, right):
    """Allow floating-point roundoff when rebuilding summaries on another host."""
    if isinstance(left, dict) and isinstance(right, dict):
        return left.keys() == right.keys() and all(equivalent(left[key], right[key]) for key in left)
    if isinstance(left, list) and isinstance(right, list):
        return len(left) == len(right) and all(equivalent(a, b) for a, b in zip(left, right))
    if isinstance(left, (int, float)) and isinstance(right, (int, float)):
        return math.isfinite(left) and math.isfinite(right) and math.isclose(left, right, rel_tol=1e-10, abs_tol=1e-12)
    return left == right


def read_campaign(directory):
    """Reject incomplete/mixed campaigns rather than silently dropping trials."""
    manifest = json.loads((directory / 'campaign.json').read_text())
    if not manifest.get('finished_unix'):
        raise ValueError('campaign has not finished')
    config = manifest['config']
    workloads = config['workloads'].split(',')
    policies = config['policies'].split(',')
    budgets = [int(value) for value in config['budgets'].split(',')]
    expected = {f'{mode}-{workload}.json' for mode in ('real', 'simulation') for workload in workloads}
    if set(manifest['completed']) != expected:
        raise ValueError('campaign file list does not match its configuration')
    results = {}
    for name in sorted(expected):
        data = json.loads((directory / name).read_text())
        if data['kind'] not in ('measured', 'simulation'):
            raise ValueError(f'{name}: unknown result mode')
        mode = 'real' if data['kind'] == 'measured' else 'simulation'
        if name != f"{mode}-{data['config']['workload']}.json":
            raise ValueError(f'{name}: mode/workload mismatch')
        for key in ('policies', 'budgets', 'repeats'):
            if data['config'][key] != config[key]:
                raise ValueError(f'{name}: campaign configuration mismatch: {key}')
        count = config['count'] if mode == 'real' else 100
        if data['config']['count'] != count or len(data['trace']) != count * (1 if mode == 'real' else 20):
            raise ValueError(f'{name}: trace length differs from campaign configuration')
        trace_hash = hashlib.sha256(json.dumps(data['trace'], sort_keys=True).encode()).hexdigest()
        if trace_hash != data['trace_sha256']:
            raise ValueError(f'{name}: trace checksum mismatch')
        if mode == 'real' and data.get('engine_git_commit') != manifest['engine_git_commit']:
            raise ValueError(f'{name}: measured engine revision mismatch')
        phases = ('cold', 'warm') if mode == 'real' else ('trace',)
        expected_rows = Counter({(policy, budget, phase, repeat): 1
                                 for policy in policies for budget in budgets
                                 for phase in phases for repeat in range(config['repeats'])})
        actual = Counter((row['policy'], row['budget_bytes'], row.get('phase', 'trace'), row['repeat'])
                         for row in data['rows'])
        if actual != expected_rows:
            raise ValueError(f'{name}: missing or duplicate trials')
        for row in data['rows']:
            if row['kind'] != data['kind'] or not math.isfinite(row['duration_seconds']) or row['duration_seconds'] <= 0:
                raise ValueError(f'{name}: invalid duration or trial mode')
        # Recompute summaries from raw rows, so edited/stale summaries cannot enter a report.
        from benchmarks.run import summarize
        rebuilt = summarize(data['rows'])
        if not equivalent(rebuilt, data['summary']):
            raise ValueError(f'{name}: summaries differ from raw trials')
        data['summary'] = rebuilt
        results[name] = data
    return manifest, results


def interval(row):
    value = row['duration_seconds']
    return f"{value['mean']:.3f} [{value['ci95_low']:.3f}, {value['ci95_high']:.3f}]"


def render(manifest, results):
    config = manifest['config']
    policies = config['policies'].split(',')
    budgets = [int(value) for value in config['budgets'].split(',')]
    measured = sum(len(data['rows']) for data in results.values() if data['kind'] == 'measured')
    simulated = sum(len(data['rows']) for data in results.values() if data['kind'] == 'simulation')
    lines = ['# Recorded campaign', '',
             f"Engine revision: `{manifest['engine_git_commit']}`. {measured} measured phase trials and "
             f'{simulated} simulated trace trials. Each cell uses {config["repeats"]} repeats.', '',
             'Real traces contain ' + str(config['count']) + ' workflows per phase, executed by two workers. '
             'Cold starts with an empty cache; warm repeats the same trace. '
             'Ratios below are no-cache mean duration / policy mean duration for the same workload, budget and phase. '
             'A value below 1 is a slowdown. These ratios have no paired confidence interval and do not establish significance.', '',
             'The short real traces test end-to-end reuse and capacity pressure. They do not establish steady-state '
             'prediction quality. With count=3, the bursty trace never crosses its four-request burst boundary. '
             'OS caches, thermal state and background activity are uncontrolled. '
             'Synthetic sweep/concurrent traces use the same sequential key pattern as repeated; '
             'they do not simulate DAG dependencies or concurrent scheduling.', '']
    latex = ['% Generated by scripts/report.py from recorded raw trials.',
             r'\begin{tabular}{lrrr}', r'\toprule',
             r'Workload & Budget (KiB) & LRU ratio & Adaptive ratio \\', r'\midrule']
    for workload in config['workloads'].split(','):
        name = f'real-{workload}.json'
        data = results[name]
        lookup = {(r['policy'], r['budget_bytes'], r['phase']): r for r in data['summary']}
        lines += [f'## Measured: {workload}', '', f'[Raw JSON]({name}) · [Trial CSV]({name[:-5]}.csv)', '']
        for budget in budgets:
            lines += [f'### {budget / 1024:g} KiB', '',
                      '| Policy | Cold seconds [95% CI] | Cold ratio | Warm seconds [95% CI] | Warm ratio |',
                      '| --- | ---: | ---: | ---: | ---: |']
            for policy in policies:
                cold, warm = (lookup[policy, budget, phase] for phase in ('cold', 'warm'))
                def ratio(row):
                    value = row['speedup_vs_none']
                    return f'{value:.2f}×' if value is not None else '—'
                lines.append(f'| {policy} | {interval(cold)} | {ratio(cold)} | {interval(warm)} | {ratio(warm)} |')
            lines += ['']
            if 'lru' in policies and 'adaptive' in policies and 'none' in policies:
                lru = lookup['lru', budget, 'cold']['speedup_vs_none']
                adaptive = lookup['adaptive', budget, 'cold']['speedup_vs_none']
                latex.append(f'{workload} & {budget // 1024} & {lru:.2f} & {adaptive:.2f} ' + r'\\')
    latex += [r'\bottomrule', r'\end{tabular}', '']
    lines += ['## Simulation', '',
              'Durations below are accumulated synthetic event costs, not elapsed scientific runtime. '
              'Identical deterministic traces are replayed on each repeat; zero-width intervals do not quantify real-world uncertainty.', '',
              '| Workload | Budget (KiB) | Policy | Synthetic seconds | Hit rate |',
              '| --- | ---: | --- | ---: | ---: |']
    for name, data in results.items():
        if data['kind'] != 'simulation':
            continue
        for row in sorted(data['summary'], key=lambda r: (r['budget_bytes'], r['policy'])):
            lines.append(f"| {data['config']['workload']} | {row['budget_bytes'] // 1024} | {row['policy']} | "
                         f"{row['duration_seconds']['mean']:.3f} | {row['hit_rate']['mean']:.3f} |")
    return '\n'.join(lines) + '\n', '\n'.join(latex)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--input', default='research/results/validated')
    parser.add_argument('--latex', default='research/paper/results.tex')
    args = parser.parse_args()
    directory = Path(args.input)
    manifest, results = read_campaign(directory)
    markdown, latex = render(manifest, results)
    (directory / 'README.md').write_text(markdown)
    Path(args.latex).write_text(latex)
    print(f'Validated {len(results)} result files; wrote campaign report and LaTeX table.')


if __name__ == '__main__':
    sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
    main()
