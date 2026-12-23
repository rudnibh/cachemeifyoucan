import hashlib
import numpy as np
import pyarrow.parquet as pq
import pytest
from workers.operations import execute, unpack, fingerprint


def run(tmp_path, op, params, inputs=()):
    table = execute(op, params, inputs, tmp_path)
    path = tmp_path / f"{op}-{len(list(tmp_path.iterdir()))}.parquet"
    pq.write_table(table, path, compression="zstd", version="2.6")
    return path


def test_ml_cached_equivalence(tmp_path):
    inputs = []
    for op, p in [("dataset", {"rows": 300, "seed": 42}), ("clean", {}), ("preprocess", {}), ("features", {}), ("pca", {"components": 8}), ("train", {"seed": 42}), ("evaluate", {})]:
        a, b = run(tmp_path, op, p, inputs), run(tmp_path, op, p, inputs)
        assert hashlib.sha256(a.read_bytes()).digest() == hashlib.sha256(b.read_bytes()).digest()
        for key in unpack(a):
            np.testing.assert_allclose(unpack(a)[key], unpack(b)[key], rtol=0, atol=0)
        inputs = [a]
    assert .7 <= unpack(inputs[0])["accuracy"][0] <= 1


def test_numerical_and_particles(tmp_path):
    matrix = run(tmp_path, "matrix", {"n": 16, "seed": 3})
    eig = unpack(run(tmp_path, "eigen", {}, [matrix]))["eigenvalues"]
    assert np.min(eig) >= -1e-12
    source = run(tmp_path, "signal", {"n": 128})
    filtered = run(tmp_path, "filter", {}, [source])
    assert np.isfinite(unpack(run(tmp_path, "integrate", {}, [filtered]))["integral"]).all()
    assert len(unpack(run(tmp_path, "fft", {}, [filtered]))["power"]) == 65
    heat = unpack(run(tmp_path, "heat", {"n": 8, "steps": 5}))["temperature"]
    assert np.max(heat) <= 1 and np.min(heat) >= 0
    events = run(tmp_path, "events", {"n": 100, "seed": 42})
    selection = run(tmp_path, "select", {}, [events])
    features = run(tmp_path, "particle_features", {}, [selection])
    counts = unpack(run(tmp_path, "histogram", {}, [features]))["counts"]
    assert 0 < sum(counts) <= 100


def test_registry_and_bounds(tmp_path):
    for op, params in [("shell", {}), ("matrix", {"n": 100000}), ("heat", {"alpha": .3}), ("events", {"dataset_hash": "../../secret"}), ("matrix", {"n": float("nan")}), ("matrix", {"n": 10.2}), ("matrix", {"command": "no"})]:
        with pytest.raises(ValueError):
            execute(op, params, [], tmp_path)
    assert fingerprint() == fingerprint()
