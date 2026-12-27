"""Run reproducible trials in an isolated, owned two-worker deployment."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import signal
import platform
import socket
import subprocess
import sys
import time
import urllib.request


def free_port():
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        return sock.getsockname()[1]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', default='research/results/release')
    parser.add_argument('--workloads', default='repeated,sweep,random,bursty,shift,large-cheap,small-expensive,concurrent')
    parser.add_argument('--budgets', default='262144,2097152')
    parser.add_argument('--count', type=int, default=3)
    parser.add_argument('--repeats', type=int, default=3)
    parser.add_argument('--policies', default='none,fifo,lru,lfu,cost,cost-per-byte,greedydual-size,dependency,predicted,adaptive')
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    os.chdir(root)
    output = Path(args.output).resolve()
    output.mkdir(parents=True, exist_ok=True)
    if (output/'campaign.json').exists():
        parser.error('output already contains a campaign; choose a new --output directory to preserve its evidence')
    data = root/'var'/f'campaign-{time.time_ns()}'
    data.mkdir(parents=True)
    api_port, *worker_ports = [free_port() for _ in range(3)]
    engine_commit = subprocess.check_output(['git', 'rev-parse', 'HEAD'], text=True).strip()
    env = {**os.environ, 'CAMPAIGN_ENGINE_COMMIT': engine_commit, 'DATA_DIR': str(data), 'LISTEN': f'127.0.0.1:{api_port}',
           'WORKERS': ','.join(f'127.0.0.1:{p}' for p in worker_ports), 'API_TOKEN': '',
           'CACHEMEIFYOUCAN_TOKEN': '', 'BENCHMARK_KEY': '', 'DATABASE_URL': '', 'REDIS_URL': '',
           'CACHE_BUDGET_BYTES': '2097152', 'RESULT_BUDGET_BYTES': str(4 << 30),
           'SCRATCH_BUDGET_BYTES': str(2 << 30), 'PYTHON': sys.executable,
           'REPLAY_BIN': str(root/'bin/replay'), 'OMP_NUM_THREADS': '1',
           'OPENBLAS_NUM_THREADS': '1', 'MKL_NUM_THREADS': '1'}
    processes = []
    manifest = {'engine_git_commit': engine_commit, 'config': vars(args), 'data_directory': str(data),
                'started_unix': time.time(), 'completed': [], 'status': 'running',
                'python': platform.python_version(),
                'files_sha256': {name: hashlib.sha256((root/name).read_bytes()).hexdigest()
                                 for name in ('bin/server', 'bin/replay', 'workers/requirements.lock',
                                              'workers/operations.py', 'benchmarks/run.py')}}
    def save():
        temporary = output/'campaign.tmp'
        temporary.write_text(json.dumps(manifest, indent=2)+'\n')
        temporary.replace(output/'campaign.json')
    def stop(_signal, _frame):
        raise KeyboardInterrupt
    signal.signal(signal.SIGTERM, stop)
    save()
    with (output/'services.log').open('w') as log:
        try:
            for port in worker_ports:
                processes.append(subprocess.Popen([sys.executable, '-m', 'workers.server'], env={**env, 'WORKER_LISTEN': f'127.0.0.1:{port}'}, stdout=log, stderr=log, start_new_session=True))
            processes.append(subprocess.Popen(['bin/server'], env=env, stdout=log, stderr=log, start_new_session=True))
            url = f'http://127.0.0.1:{api_port}'
            for _ in range(240):
                if any(p.poll() is not None for p in processes):
                    raise RuntimeError('campaign service exited; inspect services.log')
                try:
                    with urllib.request.urlopen(url+'/api/state', timeout=2) as response:
                        state = json.load(response)
                    if len(state['workers']) == 2 and all(w['available'] for w in state['workers']):
                        break
                except OSError:
                    pass
                time.sleep(.25)
            else:
                raise RuntimeError('campaign services did not become healthy')
            for mode in ('real', 'simulation'):
                for workload in args.workloads.split(','):
                    target = output/f'{mode}-{workload}.json'
                    command = [sys.executable, '-m', 'benchmarks.run', '--url', url, '--mode', mode,
                               '--policies', args.policies, '--workload', workload, '--budgets', args.budgets,
                               '--count', str(args.count if mode == 'real' else 100), '--repeats', str(args.repeats),
                               '--output', str(target)]
                    print(f'START {mode} {workload}', flush=True)
                    child = subprocess.Popen(command, env=env, start_new_session=True)
                    processes.append(child)
                    returncode = child.wait()
                    if returncode:
                        raise subprocess.CalledProcessError(returncode, command)
                    manifest['completed'].append(target.name)
                    save()
            manifest['finished_unix'] = time.time()
            manifest['status'] = 'completed'
            save()
        except BaseException as error:
            manifest['status'] = 'cancelled' if isinstance(error, KeyboardInterrupt) else 'failed'
            manifest['error'] = str(error) or type(error).__name__
            save()
            raise
        finally:
            for process in reversed(processes):
                if process.poll() is None:
                    os.killpg(process.pid, signal.SIGTERM)
            for process in processes:
                try:
                    process.wait(timeout=20)
                except subprocess.TimeoutExpired:
                    os.killpg(process.pid, signal.SIGKILL)
                    process.wait()


if __name__ == '__main__':
    main()
