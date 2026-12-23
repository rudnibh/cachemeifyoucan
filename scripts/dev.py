"""Start only this project's services and shut down their process groups together."""
import os
from pathlib import Path
import signal
import subprocess
import sys
import time


def main():
    root = Path(__file__).resolve().parents[1]
    os.chdir(root)
    if not (root / 'bin/server').exists() or not (root / 'frontend/dist/index.html').exists():
        raise SystemExit('Run make setup or make build first.')
    processes = []
    env = os.environ.copy()
    env.setdefault('DATA_DIR', str(root / 'var'))
    env['PYTHON'] = sys.executable
    env['REPLAY_BIN'] = str(root / 'bin/replay')
    env.setdefault('WORKERS', '127.0.0.1:50051,127.0.0.1:50052')
    git = subprocess.run(['git', 'rev-parse', 'HEAD'], text=True, capture_output=True)
    env['GIT_COMMIT'] = git.stdout.strip() or 'unknown'
    for name in ('OMP_NUM_THREADS', 'OPENBLAS_NUM_THREADS', 'MKL_NUM_THREADS'):
        env[name] = '1'
    def stop(_signal, _frame):
        raise KeyboardInterrupt
    signal.signal(signal.SIGTERM, stop)
    try:
        for port in (50051, 50052):
            processes.append(subprocess.Popen([sys.executable, '-m', 'workers.server'], env={**env, 'WORKER_LISTEN': f'127.0.0.1:{port}'}, start_new_session=True))
        time.sleep(2)
        processes.append(subprocess.Popen(['bin/server'], env=env, start_new_session=True))
        print('Research console: http://127.0.0.1:8080\nCtrl+C stops all project services.', flush=True)
        while all(p.poll() is None for p in processes):
            time.sleep(.5)
        raise RuntimeError('A service exited; inspect the logs above.')
    except KeyboardInterrupt:
        pass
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
