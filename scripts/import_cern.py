"""Explicit, bounded importer for the public CC0 CMS educational dimuon CSV.

The download is never performed by a worker or accepted through dashboard parameters.
Conversion creates the approved Events ROOT schema consumed by Uproot and Awkward.
"""
import argparse
import csv
import hashlib
import io
import json
from pathlib import Path
import tempfile
import urllib.request
import numpy as np
import uproot

SOURCE = 'https://opendata.cern.ch/record/545/files/Dimuon_DoubleMu.csv'
MAX_SOURCE_BYTES = 64 << 20
FIELDS = ['px1', 'py1', 'pz1', 'E1', 'px2', 'py2', 'pz2', 'E2']


def import_dataset(output_root, rows=10000, csv_path=None, expected_sha256=None):
    if not 100 <= rows <= 100000:
        raise ValueError('rows must be 100–100000')
    if csv_path:
        with Path(csv_path).open('rb') as source:
            data = source.read(MAX_SOURCE_BYTES + 1)
    else:
        with urllib.request.urlopen(SOURCE, timeout=60) as response:
            data = response.read(MAX_SOURCE_BYTES + 1)
    if len(data) > MAX_SOURCE_BYTES:
        raise ValueError('source exceeds the 64 MiB size bound')
    source_hash = hashlib.sha256(data).hexdigest()
    if expected_sha256 and expected_sha256 != source_hash:
        raise ValueError('source CSV checksum differs from expected version')
    reader = csv.DictReader(io.StringIO(data.decode('utf-8-sig')))
    if not reader.fieldnames or not set(FIELDS).issubset(reader.fieldnames):
        raise ValueError('source CSV is missing required event columns')
    records = []
    for row in reader:
        try:
            records.append({key: float(row[key]) for key in FIELDS})
        except (TypeError, ValueError) as error:
            raise ValueError('source CSV contains invalid event values') from error
        if len(records) >= rows:
            break
    arrays = {key: np.asarray([row[key] for row in records]) for key in FIELDS}
    if not records or not all(np.isfinite(a).all() for a in arrays.values()):
        raise ValueError('invalid event data')
    root = Path(output_root)
    root.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='.import-', dir=root) as staging:
        temp = Path(staging)/'events.root'
        with uproot.recreate(temp) as file:
            file.mktree('Events', arrays)
        digest = hashlib.sha256(temp.read_bytes()).hexdigest()
        output = root/f'{digest}.root'
        manifest = {'source': None if csv_path else SOURCE, 'record': 'https://opendata.cern.ch/record/545',
                    'source_kind': 'user-supplied' if csv_path else 'download', 'source_sha256': source_hash,
                    'artifact_sha256': digest, 'license': None if csv_path else 'CC0-1.0',
                    'rows': len(records), 'columns': FIELDS,
                    'conversion': f'uproot-{uproot.__version__}; educational subset, not full physics analysis'}
        manifest_path = temp.with_suffix('.json')
        manifest_path.write_text(json.dumps(manifest, indent=2)+'\n')
        template = Path(__file__).resolve().parents[1]/'workflows/particles.json'
        workflow = json.loads(template.read_text())
        workflow['name'] = 'Particles · imported dimuon subset' if csv_path else 'Particles · CERN record 545 subset'
        workflow['nodes'][0]['parameters'] = {'dataset_hash': digest, 'seed': 42}
        workflow_path = temp.with_suffix('.workflow.json')
        workflow_path.write_text(json.dumps(workflow, indent=2)+'\n')
        # Each file is published by rename. This is not a crash-atomic three-file transaction.
        temp.replace(output)
        manifest_path.replace(output.with_suffix('.json'))
        workflow_path.replace(output.with_suffix('.workflow.json'))
    return output.with_suffix('.workflow.json')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output-root', default='var/datasets')
    parser.add_argument('--rows', type=int, default=10000)
    parser.add_argument('--csv', help='Use an already downloaded record-545 CSV offline; provenance remains user-supplied')
    parser.add_argument('--expected-sha256', help='Pin the source CSV checksum for repeat imports')
    args = parser.parse_args()
    try:
        output = import_dataset(args.output_root, args.rows, args.csv, args.expected_sha256)
    except ValueError as error:
        parser.error(str(error))
    print(output)


if __name__ == '__main__':
    main()
