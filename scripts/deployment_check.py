"""Check the actual Compose PostgreSQL/Redis/two-worker deployment over its API."""
import json
from pathlib import Path
import time
import urllib.request


def call(path, data=None):
    request = urllib.request.Request('http://127.0.0.1:8080/api/'+path,
                                     data=json.dumps(data).encode() if data is not None else None,
                                     headers={'Content-Type': 'application/json'})
    with urllib.request.urlopen(request, timeout=10) as response:
        return json.load(response)


def main():
    for _ in range(180):
        try:
            state = call('state')
            if state['metadata'] == 'postgresql' and len(state['workers']) == 2 and all(w['available'] for w in state['workers']):
                break
        except OSError:
            pass
        time.sleep(1)
    else:
        raise RuntimeError('Compose services did not become healthy')
    workflow = json.loads(Path('workflows/ml.json').read_text())
    results = []
    for _ in range(2):
        run_id = call('runs', workflow)['id']
        for _ in range(300):
            run = call('runs/'+run_id)
            if run['state'] in ('completed', 'failed', 'cancelled'):
                break
            time.sleep(1)
        assert run['state'] == 'completed', run
        results.append(run)
    assert results[1]['tasks']['evaluate']['state'] == 'cache_hit', results[1]
    assert results[0]['tasks']['evaluate']['checksum'] == results[1]['tasks']['evaluate']['checksum']
    Path('research/results').mkdir(parents=True, exist_ok=True)
    Path('research/results/compose.json').write_text(json.dumps({'kind': 'deployment-check', 'metadata': state['metadata'], 'workers': len(state['workers']), 'runs': [r['id'] for r in results]}, indent=2)+'\n')
    print('PASS: Compose PostgreSQL metadata, two workers, real ML and warm reuse')


if __name__ == '__main__':
    main()
