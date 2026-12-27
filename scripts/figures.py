"""Generate scientific figures from recorded benchmark JSON, with no fallback data."""
import argparse
import hashlib
import json
from pathlib import Path
import matplotlib
matplotlib.use('Agg')
import matplotlib.pyplot as plt


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--input', default='research/results/latest.json')
    parser.add_argument('--output', default='research/figures')
    parser.add_argument('--phase', choices=['cold', 'warm'], default='cold', help='phase for measured results')
    args = parser.parse_args()
    source = Path(args.input)
    if not source.exists():
        raise SystemExit('No measured results found. Run make benchmark-quick first.')
    data = json.loads(source.read_text())
    if 'summary' not in data:
        raise SystemExit('Input is not a benchmark result file.')
    output = Path(args.output)
    output.mkdir(parents=True, exist_ok=True)
    phase = args.phase if data['kind'] == 'measured' else 'trace'
    rows = [r for r in data['summary'] if r['phase'] == phase]
    if not rows:
        raise SystemExit(f'No {phase} summaries found.')
    for metric, title, unit in [('duration_seconds', 'End-to-end runtime', 's'), ('hit_rate', 'Cache hit rate', 'ratio'), ('cpu_seconds', 'Task CPU time', 's'), ('p95_seconds', 'Tail latency', 's')]:
        if not all(metric in row for row in rows):
            continue
        if data['kind'] == 'simulation':
            title = {'duration_seconds': 'Synthetic execution cost', 'p95_seconds': 'Synthetic event tail cost'}.get(metric, title)
        fig, ax = plt.subplots(figsize=(7.5, 4.5), constrained_layout=True)
        policies = sorted({r['policy'] for r in rows})
        budgets = sorted({r['budget_bytes'] for r in rows})
        if len(budgets) > 1:
            for policy in policies:
                selected = sorted([r for r in rows if r['policy'] == policy], key=lambda r: r['budget_bytes'])
                y = [r[metric]['mean'] for r in selected]
                error = [max(0, r[metric]['ci95_high']-r[metric]['mean']) if r[metric]['ci95_high'] is not None else 0 for r in selected]
                ax.errorbar([r['budget_bytes']/1048576 for r in selected], y, yerr=error, label=policy, marker='o', capsize=3)
            ax.set_xlabel('Cache budget (MiB)')
            ax.legend(fontsize=8, ncols=2)
        else:
            selected = sorted(rows, key=lambda r: r['policy'])
            ax.bar([r['policy'] for r in selected], [r[metric]['mean'] for r in selected], yerr=[max(0, r[metric]['ci95_high']-r[metric]['mean']) if r[metric]['ci95_high'] is not None else 0 for r in selected], capsize=3, color=['#7152b8' if r['policy']=='adaptive' else '#217b99' for r in selected])
            ax.tick_params(axis='x', rotation=30)
        ax.set_ylabel(f'{title} ({unit})')
        subtitle = (f'95% Student-t intervals; {phase} trace' if data['kind'] == 'measured'
                    else 'Synthetic event costs; deterministic repeated trace')
        ax.set_title(f"{data['kind'].upper()} · {data['config']['workload']} · {title}\n{subtitle}")
        ax.grid(axis='y', alpha=.2)
        fig.savefig(output/f'{metric}.pdf')
        fig.savefig(output/f'{metric}.png', dpi=180)
        plt.close(fig)
    (output/'source.json').write_text(json.dumps({
        'input': str(source), 'sha256': hashlib.sha256(source.read_bytes()).hexdigest(),
        'kind': data['kind'], 'phase': phase, 'trace_sha256': data['trace_sha256'],
        'engine_git_commit': data.get('engine_git_commit'), 'git_commit': data['git_commit'],
    }, indent=2)+'\n')
    print(f'Figures generated from {source} ({data["kind"]}).')


if __name__ == '__main__':
    main()
