"""Delete only rebuildable artifacts; preserve runtime state and research evidence."""
from pathlib import Path
import shutil
root = Path(__file__).resolve().parents[1]
for relative in ('bin', 'frontend/dist', 'frontend/playwright-report', 'frontend/test-results', '.pytest_cache', '.ruff_cache'):
    path = root / relative
    if path.exists():
        shutil.rmtree(path)
print('Removed build/test outputs. Preserved var/ and research/results/.')
