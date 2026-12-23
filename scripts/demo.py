"""A real offline demonstration. Clears only reusable cache entries."""
import json
from pathlib import Path
import sys
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from benchmarks.run import API


def main():
    api = API('http://127.0.0.1:8080')
    workflow = json.loads(Path('workflows/ml.json').read_text())
    api.call('cache', 'DELETE')
    print('1. Cold execution: real digits preprocessing and model training.')
    cold = api.run(workflow)
    workflow['version'] += 1
    workflow['nodes'][5]['parameters']['c'] = 2
    print('2. Changed model parameter C=2. Reusing unchanged preprocessing.')
    warm = api.run(workflow)
    for title, run in [('cold', cold), ('changed model', warm)]:
        print(f"{title}: {run['id']} / {run['duration_seconds']:.3f}s")
        print('  ' + ', '.join(f"{n}: {t['state']}" for n, t in run['tasks'].items()))
    assert warm['tasks']['pca']['state'] == 'cache_hit'
    assert warm['tasks']['train']['state'] == 'computed'
    assert warm['tasks']['dataset']['state'] == 'skipped'
    result = api.call('benchmarks', 'POST', {'mode': 'real', 'workload': 'sweep', 'policies': ['none', 'lru', 'adaptive'], 'budget_bytes': 262144, 'count': 3, 'repeats': 2, 'seed': 42})
    print('3. Constrained-budget comparison started:', result['id'])
    print('Open Benchmark Lab for measured results. No speedup is assumed.')


if __name__ == '__main__':
    main()
