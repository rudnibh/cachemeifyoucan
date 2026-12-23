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
import urllib.request
import numpy as np
import uproot

SOURCE = 'https://opendata.cern.ch/record/545/files/Dimuon_DoubleMu.csv'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output-root', default='var/datasets')
    parser.add_argument('--rows', type=int, default=10000)
    parser.add_argument('--csv', help='Use an already downloaded record-545 CSV offline')
    parser.add_argument('--expected-sha256', help='Pin the source CSV checksum for repeat imports')
    args = parser.parse_args()
    if not 100 <= args.rows <= 100000:
        parser.error('--rows must be 100–100000')
    if args.csv:
        data = Path(args.csv).read_bytes()
    else:
        with urllib.request.urlopen(SOURCE, timeout=60) as response:
            data = response.read((64 << 20)+1)
    if len(data) > 64 << 20:
        raise ValueError('source exceeds the 64 MiB download bound')
    source_hash = hashlib.sha256(data).hexdigest()
    if args.expected_sha256 and args.expected_sha256 != source_hash:
        raise ValueError('source CSV checksum differs from expected version')
    fields = ['px1', 'py1', 'pz1', 'E1', 'px2', 'py2', 'pz2', 'E2']
    rows = []
    for row in csv.DictReader(io.StringIO(data.decode('utf-8-sig'))):
        rows.append({key: float(row[key]) for key in fields})
        if len(rows) >= args.rows:
            break
    arrays = {key: np.asarray([row[key] for row in rows]) for key in fields}
    if not rows or not all(np.isfinite(a).all() for a in arrays.values()):
        raise ValueError('invalid event data')
    root = Path(args.output_root)
    root.mkdir(parents=True, exist_ok=True)
    temp = root/'import.root'
    with uproot.recreate(temp) as file:
        file['Events'] = arrays
    digest = hashlib.sha256(temp.read_bytes()).hexdigest()
    output = root/f'{digest}.root'
    temp.replace(output)
    manifest = {'source': SOURCE, 'record': 'https://opendata.cern.ch/record/545', 'source_sha256': source_hash,
                'artifact_sha256': digest, 'license': 'CC0-1.0', 'rows': len(rows), 'columns': fields,
                'conversion': f'uproot-{uproot.__version__}; educational subset, not full physics analysis'}
    output.with_suffix('.json').write_text(json.dumps(manifest, indent=2)+'\n')
    workflow = json.loads(Path('workflows/particles.json').read_text())
    workflow['name'] = 'Particles · CERN record 545 subset'
    workflow['nodes'][0]['parameters'] = {'dataset_hash': digest, 'seed': 42}
    output.with_suffix('.workflow.json').write_text(json.dumps(workflow, indent=2)+'\n')
    print(output.with_suffix('.workflow.json'))


if __name__ == '__main__':
    main()
