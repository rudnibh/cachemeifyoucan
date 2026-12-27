"""Campaign cancellation owns all subprocesses and preserves partial evidence."""
import io
import json
import signal
import subprocess
import sys

import pytest

from scripts import campaign


def test_existing_campaign_is_never_overwritten(tmp_path, monkeypatch):
    path = tmp_path/'campaign.json'
    path.write_text('original evidence')
    monkeypatch.setattr(sys, 'argv', ['campaign', '--output', str(tmp_path)])
    with pytest.raises(SystemExit):
        campaign.main()
    assert path.read_text() == 'original evidence'


@pytest.mark.parametrize('failure', ['cancel', 'exit'])
def test_failed_child_is_owned_and_manifest_survives(tmp_path, monkeypatch, failure):
    children, killed = [], []

    class Process:
        def __init__(self, command, **kwargs):
            assert kwargs['start_new_session']
            self.benchmark = 'benchmarks.run' in command
            self.pid = 5000 + len(children)
            self.finished = False
            self.waited = False
            children.append(self)

        def poll(self):
            return 0 if self.finished else None

        def wait(self, timeout=None):
            if self.benchmark and not self.waited:
                self.waited = True
                if failure == 'cancel':
                    raise KeyboardInterrupt
                self.finished = True
                return 7
            self.finished = True
            return 0

    monkeypatch.setattr(sys, 'argv', ['campaign', '--output', str(tmp_path)])
    monkeypatch.setattr(campaign, 'free_port', lambda: 12345)
    monkeypatch.setattr(campaign.subprocess, 'check_output', lambda *a, **k: 'revision\n')
    monkeypatch.setattr(campaign.subprocess, 'Popen', Process)
    monkeypatch.setattr(campaign.os, 'killpg', lambda pid, sig: killed.append((pid, sig)))
    monkeypatch.setattr(campaign.signal, 'signal', lambda *a: None)
    monkeypatch.setattr(campaign.urllib.request, 'urlopen', lambda *a, **k: io.BytesIO(
        b'{"workers":[{"available":true},{"available":true}]}'))
    # CI's test target builds binaries first, but unit tests should also work before a build.
    original_read = campaign.Path.read_bytes
    monkeypatch.setattr(campaign.Path, 'read_bytes', lambda path: b'test-binary'
                        if path.name in ('server', 'replay') else original_read(path))
    expected_error = KeyboardInterrupt if failure == 'cancel' else subprocess.CalledProcessError
    with pytest.raises(expected_error):
        campaign.main()
    manifest = json.loads((tmp_path/'campaign.json').read_text())
    assert manifest['status'] == ('cancelled' if failure == 'cancel' else 'failed')
    assert 'finished_unix' not in manifest
    assert manifest['completed'] == []
    assert len(children) == 4  # two workers, API, benchmark child
    assert all(process.finished for process in children)
    assert (children[0].pid, signal.SIGTERM) in killed
    if failure == 'cancel':
        assert (children[-1].pid, signal.SIGTERM) in killed
