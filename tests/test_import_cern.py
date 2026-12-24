import concurrent.futures
import hashlib
import io
import json

import numpy as np
import pytest
import uproot

from scripts import import_cern
from workers.operations import execute


def source_csv(count=120, value='1'):
    return (','.join(import_cern.FIELDS) + '\n' + (','.join([value] * 8) + '\n') * count).encode()


def test_offline_import_and_worker(tmp_path, monkeypatch):
    data = source_csv()
    source = tmp_path/'source.csv'
    source.write_bytes(data)
    root = tmp_path/'datasets'
    monkeypatch.chdir(tmp_path)  # Template lookup must not depend on the caller's working directory.
    workflow_path = import_cern.import_dataset(root, 100, source, hashlib.sha256(data).hexdigest())
    workflow = json.loads(workflow_path.read_text())
    digest = workflow['nodes'][0]['parameters']['dataset_hash']
    artifact = root/f'{digest}.root'
    manifest = json.loads((root/f'{digest}.json').read_text())
    assert hashlib.sha256(artifact.read_bytes()).hexdigest() == digest
    assert manifest['source_sha256'] == hashlib.sha256(data).hexdigest()
    assert manifest['rows'] == 100
    assert manifest['source_kind'] == 'user-supplied'
    assert manifest['source'] is None and manifest['license'] is None
    with uproot.open(artifact) as file:
        assert file['Events'].num_entries == 100
        np.testing.assert_array_equal(file['Events']['px1'].array(library='np'), np.ones(100))
    table = execute('events', {'dataset_hash': digest}, [], tmp_path)
    assert table.num_rows > 0
    artifact.write_bytes(b'corrupt')
    with pytest.raises(ValueError, match='checksum'):
        execute('events', {'dataset_hash': digest}, [], tmp_path)
    assert not list(root.glob('.import-*'))


@pytest.mark.parametrize('data', [b'', b'wrong\n1\n', source_csv(0), source_csv(value='nan'), source_csv(value='oops'), b','.join(x.encode() for x in import_cern.FIELDS) + b'\n1\n'], ids=['empty', 'columns', 'no-events', 'nonfinite', 'nonnumeric', 'short-row'])
def test_invalid_sources_leave_no_artifacts(tmp_path, data):
    source = tmp_path/'source.csv'
    source.write_bytes(data)
    root = tmp_path/'datasets'
    with pytest.raises(ValueError):
        import_cern.import_dataset(root, csv_path=source)
    assert not root.exists()


def test_bounds_and_checksum(tmp_path, monkeypatch):
    source = tmp_path/'source.csv'
    source.write_bytes(source_csv())
    for rows in (99, 100001):
        with pytest.raises(ValueError, match='rows'):
            import_cern.import_dataset(tmp_path/'datasets', rows, source)
    with pytest.raises(ValueError, match='checksum'):
        import_cern.import_dataset(tmp_path/'datasets', csv_path=source, expected_sha256='0' * 64)
    monkeypatch.setattr(import_cern, 'MAX_SOURCE_BYTES', 16)
    with pytest.raises(ValueError, match='size bound'):
        import_cern.import_dataset(tmp_path/'datasets', csv_path=source)
    assert not (tmp_path/'datasets').exists()


def test_download_is_bounded_and_records_provenance(tmp_path, monkeypatch):
    reads = []

    class Response(io.BytesIO):
        def read(self, size=-1):
            reads.append(size)
            return super().read(size)

    def download(url, timeout):
        assert url == import_cern.SOURCE and timeout == 60
        return Response(source_csv(3))

    monkeypatch.setattr(import_cern.urllib.request, 'urlopen', download)
    path = import_cern.import_dataset(tmp_path/'datasets')
    digest = json.loads(path.read_text())['nodes'][0]['parameters']['dataset_hash']
    manifest = json.loads((path.parent/f'{digest}.json').read_text())
    assert reads == [import_cern.MAX_SOURCE_BYTES + 1]
    assert manifest['rows'] == 3  # A short input is not padded.
    assert manifest['source'] == import_cern.SOURCE
    assert manifest['license'] == 'CC0-1.0'


def test_failed_conversion_cleans_staging(tmp_path, monkeypatch):
    source = tmp_path/'source.csv'
    source.write_bytes(source_csv())

    def fail(*args, **kwargs):
        raise OSError('injected conversion failure')

    monkeypatch.setattr(import_cern.uproot, 'recreate', fail)
    root = tmp_path/'datasets'
    with pytest.raises(OSError, match='injected'):
        import_cern.import_dataset(root, csv_path=source)
    assert list(root.iterdir()) == []


def test_concurrent_imports_do_not_share_staging(tmp_path):
    source = tmp_path/'source.csv'
    source.write_bytes(source_csv())
    root = tmp_path/'datasets'
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        paths = list(pool.map(lambda _: import_cern.import_dataset(root, csv_path=source), range(4)))
    for path in paths:
        digest = json.loads(path.read_text())['nodes'][0]['parameters']['dataset_hash']
        assert hashlib.sha256((root/f'{digest}.root').read_bytes()).hexdigest() == digest
        assert json.loads((root/f'{digest}.json').read_text())['rows'] == 120
    assert not list(root.glob('.import-*'))
