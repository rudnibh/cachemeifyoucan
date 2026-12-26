"""Live gRPC/API integration using an isolated artifact volume and real scientific tasks."""
import concurrent.futures
import hashlib
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from benchmarks.run import API


def main():
    root = Path(__file__).resolve().parents[1]
    os.chdir(root)
    with tempfile.TemporaryDirectory(prefix='cachemeifyoucan-integration-') as directory:
        env = {**os.environ, 'DATA_DIR': directory, 'WORKER_LISTEN': '127.0.0.1:15051', 'WORKERS': '127.0.0.1:15051',
               'LISTEN': '127.0.0.1:18080', 'API_INTERNAL_URL': 'http://127.0.0.1:18080', 'PYTHON': sys.executable,
               'CACHE_POLICY': 'lru', 'CACHE_BUDGET_BYTES': str(64 << 20), 'RESULT_BUDGET_BYTES': str(64 << 20),
               'API_TOKEN': '', 'DATABASE_URL': '', 'REDIS_URL': ''}
        processes = []
        with open(Path(directory)/'services.log', 'w+') as log:
            try:
                processes.append(subprocess.Popen([sys.executable, '-m', 'workers.server'], env=env, stdout=log, stderr=log, start_new_session=True))
                processes.append(subprocess.Popen(['bin/server'], env=env, stdout=log, stderr=log, start_new_session=True))
                api = API('http://127.0.0.1:18080')
                for _ in range(120):
                    try:
                        if any(w['available'] for w in api.call('state')['workers']):
                            break
                    except Exception:
                        pass
                    time.sleep(.25)
                else:
                    raise AssertionError('services failed to become healthy')
                workflow = json.loads(Path('workflows/ml.json').read_text())
                workflow['nodes'][0]['parameters']['rows'] = 300
                cold = api.run(workflow)
                assert all(t['state'] == 'computed' for t in cold['tasks'].values()), cold
                warm = api.run(workflow)
                assert warm['tasks']['evaluate']['state'] == 'cache_hit'
                assert sum(t['state'] == 'skipped' for t in warm['tasks'].values()) == 6
                workflow['nodes'][5]['parameters']['c'] = 2
                changed = api.run(workflow)
                assert changed['tasks']['pca']['state'] == 'cache_hit'
                assert changed['tasks']['train']['state'] == 'computed'
                output = changed['tasks']['evaluate']
                (Path(directory)/'cache/objects'/output['checksum']).write_bytes(b'corrupt')
                repaired = api.run(workflow)
                assert repaired['tasks']['evaluate']['state'] == 'computed'
                assert repaired['tasks']['evaluate']['checksum'] == output['checksum']
                print('PASS: live cold/warm/parameter reuse and corrupt-artifact recomputation')
                api.call('cache', 'DELETE')
                with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
                    runs = list(pool.map(api.run, [workflow, workflow]))
                assert sum(t['state'] == 'computed' for r in runs for t in r['tasks'].values()) == 7
                print('PASS: simultaneous workflow deduplication')
                api.call('cache', 'PUT', {'policy': 'none', 'budget_bytes': 0})
                uncached = api.run(workflow)
                assert uncached['tasks']['evaluate']['checksum'] == repaired['tasks']['evaluate']['checksum']
                assert api.call('cache')['used_bytes'] == 0
                print('PASS: cached/uncached numerical output equivalence')
                for saved in (cold, uncached):
                    url = api.url + f'/api/runs/{saved["id"]}/outputs/evaluate'
                    with urllib.request.urlopen(url, timeout=10) as response:
                        assert hashlib.sha256(response.read()).hexdigest() == saved['tasks']['evaluate']['checksum']
                assert api.call('cache')['used_bytes'] == 0
                retained = Path(directory)/'results'/uncached['id']/'evaluate.parquet'
                retained.write_bytes(b'tampered result')
                try:
                    urllib.request.urlopen(api.url + f'/api/runs/{uncached["id"]}/outputs/evaluate', timeout=10)
                except urllib.error.HTTPError as error:
                    assert error.code == 409
                else:
                    raise AssertionError('corrupt retained result was served')
                api.call(f'runs/{uncached["id"]}/outputs', 'DELETE')
                deleted = api.call(f'runs/{uncached["id"]}')
                assert deleted['state'] == 'completed' and not deleted.get('outputs')
                assert not retained.exists()
                print('PASS: retained cached/uncached outputs, corruption detection, and deletion')
                for name in ('numerical', 'particles'):
                    result = api.run(json.loads(Path(f'workflows/{name}.json').read_text()))
                    assert result['state'] == 'completed'
                print('PASS: numerical and offline particle workflows')
                run_id = api.call('runs', 'POST', workflow)['id']
                for _ in range(100):
                    active = api.call(f'runs/{run_id}')
                    if any(t['state'] == 'running' for t in active['tasks'].values()):
                        break
                    time.sleep(.01)
                else:
                    raise AssertionError(f'run did not start before cancellation: {active}')
                api.call(f'runs/{run_id}/cancel', 'POST')
                for _ in range(100):
                    cancelled = api.call(f'runs/{run_id}')
                    if cancelled['state'] == 'cancelled':
                        break
                    time.sleep(.05)
                assert cancelled['state'] == 'cancelled', cancelled
                assert not any(t['state'] in ('running', 'pending', 'failed') for t in cancelled['tasks'].values()), cancelled
                print('PASS: task cancellation')
                original = api.call('cache')
                benchmark_id = api.call('benchmarks', 'POST', {
                    'policies': ['lru'], 'budget_bytes': 1 << 20, 'repeats': 2,
                    'count': 2, 'seed': 42, 'workload': 'large-cheap', 'mode': 'real',
                })['id']
                for _ in range(1200):
                    benchmark = next(b for b in api.call('benchmarks') if b['id'] == benchmark_id)
                    if benchmark['state'] != 'running' and not api.call('state')['benchmark_running']:
                        break
                    time.sleep(.1)
                else:
                    raise AssertionError('API-managed benchmark did not finish')
                assert benchmark['state'] == 'completed', benchmark
                assert benchmark['result']['kind'] == 'measured', benchmark
                assert len(benchmark['result']['rows']) == 4, benchmark
                restored = api.call('cache')
                assert (restored['policy'], restored['budget_bytes']) == (original['policy'], original['budget_bytes'])
                print('PASS: API-managed real benchmark, private reservation, and configuration restoration')
                cancelled_benchmark_id = api.call('benchmarks', 'POST', {
                    'policies': ['lru'], 'budget_bytes': 1 << 20, 'repeats': 2,
                    'count': 10, 'seed': 42, 'workload': 'repeated', 'mode': 'real',
                })['id']
                for _ in range(300):
                    if any(r['state'] in ('queued', 'running') for r in api.call('runs')):
                        break
                    time.sleep(.1)
                else:
                    raise AssertionError('benchmark did not submit a run before cancellation')
                api.call('benchmarks/cancel', 'POST')
                for _ in range(300):
                    if not api.call('state')['benchmark_running']:
                        break
                    time.sleep(.1)
                else:
                    raise AssertionError('cancelled benchmark did not release reservation')
                stopped = next(b for b in api.call('benchmarks') if b['id'] == cancelled_benchmark_id)
                assert stopped['state'] == 'cancelled', stopped
                assert not any(r['state'] in ('queued', 'running') for r in api.call('runs'))
                restored = api.call('cache')
                assert (restored['policy'], restored['budget_bytes']) == (original['policy'], original['budget_bytes'])
                api.call('cache', 'DELETE')
                print('PASS: benchmark cancellation drains real runs and restores configuration before release')
                report = {'kind': 'measured-integration-check', 'cold_seconds': cold['duration_seconds'],
                          'warm_seconds': warm['duration_seconds'], 'changed_seconds': changed['duration_seconds'],
                          'checks': 10, 'environment': cold['provenance']}
                Path('research/results').mkdir(parents=True, exist_ok=True)
                Path('research/results/integration.json').write_text(json.dumps(report, indent=2)+'\n')
            except Exception:
                log.flush()
                log.seek(0)
                print(log.read(), file=sys.stderr)
                raise
            finally:
                for process in reversed(processes):
                    if process.poll() is None:
                        os.killpg(process.pid, signal.SIGTERM)
                for process in processes:
                    try:
                        process.wait(timeout=12)
                    except subprocess.TimeoutExpired:
                        os.killpg(process.pid, signal.SIGKILL)
                        process.wait()


if __name__ == '__main__':
    main()
