"""Publication must reject incomplete trials, stale summaries and mixed evidence."""
import copy
import hashlib
import json

import pytest

from benchmarks.run import summarize
from scripts.report import read_campaign, render


@pytest.fixture
def campaign(tmp_path):
    config = {'workloads': 'repeated', 'policies': 'none,lru,adaptive',
              'budgets': '262144', 'count': 3, 'repeats': 3}
    manifest = {'finished_unix': 123, 'engine_git_commit': 'test-revision', 'config': config,
                'completed': ['real-repeated.json', 'simulation-repeated.json']}
    (tmp_path/'campaign.json').write_text(json.dumps(manifest))
    for mode in ('real', 'simulation'):
        kind = 'measured' if mode == 'real' else 'simulation'
        phases = ('cold', 'warm') if mode == 'real' else ('trace',)
        rows = [{'policy': policy, 'budget_bytes': 262144, 'phase': phase, 'repeat': repeat,
                 'duration_seconds': (10 if policy == 'none' else 5) + repeat, 'kind': kind,
                 'hit_rate': 0 if policy == 'none' else .5}
                for policy in config['policies'].split(',') for phase in phases for repeat in range(3)]
        trace = ['fixture-event'] * (3 if mode == 'real' else 2000)
        data = {'kind': kind, 'engine_git_commit': 'test-revision',
                'config': {**config, 'workload': 'repeated', 'count': 3 if mode == 'real' else 100},
                'trace': trace, 'trace_sha256': hashlib.sha256(json.dumps(trace, sort_keys=True).encode()).hexdigest(),
                'rows': rows, 'summary': summarize(rows)}
        (tmp_path/f'{mode}-repeated.json').write_text(json.dumps(data))
    return tmp_path


def test_complete_report_uses_raw_evidence(campaign):
    manifest, results = read_campaign(campaign)
    markdown, latex = render(manifest, results)
    assert '18 measured phase trials and 9 simulated trace trials' in markdown
    assert '11.000 [' in markdown
    assert '1.83×' in markdown
    assert 'synthetic event costs' in markdown
    assert 'repeated & 256 & 1.83 & 1.83' in latex


@pytest.mark.parametrize('fault', ['missing', 'duplicate', 'summary', 'trace', 'revision', 'duration', 'config'])
def test_rejects_bad_evidence(campaign, fault):
    path = campaign/'real-repeated.json'
    data = json.loads(path.read_text())
    if fault == 'missing':
        data['rows'].pop()
    elif fault == 'duplicate':
        data['rows'].append(copy.deepcopy(data['rows'][0]))
    elif fault == 'summary':
        data['summary'][0]['duration_seconds']['mean'] = 999
    elif fault == 'trace':
        data['trace'].append({'changed': True})
    elif fault == 'revision':
        data['engine_git_commit'] = 'different'
    elif fault == 'config':
        data['config']['count'] = 12
    else:
        data['rows'][0]['duration_seconds'] = float('inf')
    path.write_text(json.dumps(data))
    with pytest.raises(ValueError):
        read_campaign(campaign)


def test_rejects_unfinished_campaign(campaign):
    path = campaign/'campaign.json'
    data = json.loads(path.read_text())
    del data['finished_unix']
    path.write_text(json.dumps(data))
    with pytest.raises(ValueError, match='not finished'):
        read_campaign(campaign)
