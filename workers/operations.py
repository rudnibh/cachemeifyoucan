"""Approved deterministic operations. No user code, URLs, pickle, or shell evaluation."""
from __future__ import annotations
import hashlib
import json
import os
import platform
from pathlib import Path
import numpy as np
import pyarrow as pa
import pyarrow.parquet as pq
import scipy
from scipy import integrate, signal
import sklearn
from sklearn.datasets import load_digits
from sklearn.decomposition import PCA
from sklearn.linear_model import LogisticRegression
from sklearn.metrics import accuracy_score
from sklearn.model_selection import train_test_split
from sklearn.preprocessing import StandardScaler
import awkward as ak
import uproot

REGISTRY = {
    "dataset": {"seed", "rows"}, "clean": set(), "preprocess": set(),
    "features": {"power"}, "pca": {"components"}, "train": {"c", "seed"},
    "evaluate": set(), "matrix": {"n", "seed"}, "eigen": set(),
    "signal": {"n", "seed", "frequency"}, "fft": set(), "filter": {"cutoff"},
    "integrate": set(), "heat": {"n", "steps", "alpha", "seed"},
    "events": {"n", "seed", "dataset_hash"}, "select": {"pt_min"},
    "particle_features": set(), "histogram": {"bins", "mass_min", "mass_max"},
}


def fingerprint():
    """Includes code, actual library versions, platform, and numerical thread settings."""
    digits = load_digits()
    dataset_hash = hashlib.sha256(digits.data.astype("<f8").tobytes() + digits.target.astype("<i8").tobytes()).hexdigest()
    data = {"digits_sha256": dataset_hash, "python": platform.python_version(), "machine": platform.machine(),
            "platform": platform.platform(), "numpy": np.__version__, "scipy": scipy.__version__,
            "sklearn": sklearn.__version__, "arrow": pa.__version__, "awkward": ak.__version__,
            "uproot": uproot.__version__, "operations": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
            "threads": {k: os.getenv(k, "unset") for k in ("OMP_NUM_THREADS", "OPENBLAS_NUM_THREADS", "MKL_NUM_THREADS")}}
    return hashlib.sha256(json.dumps(data, sort_keys=True).encode()).hexdigest(), data


def number(p, key, default, low, high, integer=False):
    value = p.get(key, default)
    if isinstance(value, bool) or not isinstance(value, (float, int)) or not np.isfinite(value) or not low <= value <= high:
        raise ValueError(f"{key} must be within [{low}, {high}]")
    if integer and int(value) != value:
        raise ValueError(f"{key} must be an integer")
    return int(value) if integer else float(value)


def pack(arrays, metadata=None):
    """One row of Arrow list columns; shape metadata roundtrips arbitrary numeric arrays."""
    shapes = {k: list(np.asarray(v).shape) for k, v in arrays.items()}
    table = pa.table({k: pa.array([np.asarray(v).ravel().tolist()], type=pa.list_(pa.float64())) for k, v in arrays.items()})
    return table.replace_schema_metadata({b"shapes": json.dumps(shapes, sort_keys=True).encode(),
                                          b"provenance": json.dumps(metadata or {}, sort_keys=True).encode()})


def unpack(path):
    table = pq.read_table(path)
    shapes = json.loads(table.schema.metadata[b"shapes"])
    return {k: np.asarray(table[k][0].as_py(), dtype=float).reshape(shape) for k, shape in shapes.items()}


def execute(op, p, paths, data_root):
    if op not in REGISTRY or set(p) - REGISTRY[op]:
        raise ValueError("unknown operation or parameter")
    a = unpack(paths[0]) if paths else {}
    seed = number(p, "seed", 42, 0, 2**31 - 1, True) if "seed" in REGISTRY[op] else 42
    rng = np.random.default_rng(seed)
    meta = {"operation": op, "parameters": p, "seed": seed}
    if op == "dataset":
        d = load_digits()
        count = number(p, "rows", 1500, 100, 1797, True)
        x, y = d.data[:count], d.target[:count]
        train, test = train_test_split(np.arange(count), test_size=.25, random_state=seed, stratify=y)
        a = {"x_train": x[train], "y_train": y[train], "x_test": x[test], "y_test": y[test]}
        meta.update(source="https://archive.ics.uci.edu/dataset/80/optical+recognition+of+handwritten+digits",
                    license="CC-BY-4.0", version=f"sklearn-{sklearn.__version__}-digits",
                    content_sha256=hashlib.sha256(d.data.astype('<f8').tobytes()+d.target.astype('<i8').tobytes()).hexdigest())
    elif op == "clean":
        a = {k: np.nan_to_num(v, nan=0, posinf=0, neginf=0) for k, v in a.items()}
    elif op == "preprocess":
        scaler = StandardScaler().fit(a["x_train"])
        for k in ("x_train", "x_test"):
            a[k] = scaler.transform(a[k])
    elif op == "features":
        power = number(p, "power", 1, 1, 2, True)
        for k in ("x_train", "x_test"):
            a[k] = np.concatenate([a[k]**i for i in range(1, power+1)], axis=1)
    elif op == "pca":
        model = PCA(n_components=number(p, "components", 16, 2, min(64, a["x_train"].shape[1]), True), svd_solver="full")
        a["x_train"] = model.fit_transform(a["x_train"])
        a["x_test"] = model.transform(a["x_test"])
    elif op == "train":
        model = LogisticRegression(C=number(p, "c", 1, .0001, 1000), max_iter=1000, random_state=seed)
        model.fit(a["x_train"], a["y_train"])
        a = {"prediction": model.predict(a["x_test"]), "truth": a["y_test"], "coefficients": model.coef_}
    elif op == "evaluate":
        a = {"accuracy": np.asarray([accuracy_score(a["truth"], a["prediction"])])}
    elif op == "matrix":
        n = number(p, "n", 128, 8, 512, True)
        x = rng.normal(size=(n, n))
        a = {"matrix": x.T @ x / n}
    elif op == "eigen":
        a = {"eigenvalues": np.linalg.eigvalsh(a["matrix"])}
    elif op == "signal":
        n = number(p, "n", 16384, 128, 262144, True)
        t = np.linspace(0, 10, n)
        a = {"time": t, "signal": np.sin(2*np.pi*number(p, "frequency", 5, .1, 100)*t)+rng.normal(0, .1, n)}
    elif op == "fft":
        transformed = np.fft.rfft(a["signal"])
        a = {"power": np.abs(transformed)**2, "frequency": np.fft.rfftfreq(a["signal"].size, a["time"][1]-a["time"][0])}
    elif op == "filter":
        sos = signal.butter(4, number(p, "cutoff", .1, .001, .99), output="sos")
        a["signal"] = signal.sosfiltfilt(sos, a["signal"])
    elif op == "integrate":
        a = {"integral": np.asarray([integrate.simpson(a["signal"], x=a["time"])])}
    elif op == "heat":
        n = number(p, "n", 64, 8, 256, True)
        steps = number(p, "steps", 100, 1, 2000, True)
        alpha = number(p, "alpha", .2, .001, .25)
        u = rng.random((n, n))
        for _ in range(steps):
            u[1:-1, 1:-1] += alpha*(u[:-2, 1:-1]+u[2:, 1:-1]+u[1:-1, :-2]+u[1:-1, 2:]-4*u[1:-1, 1:-1])
            u[0, :] = u[-1, :] = u[:, 0] = u[:, -1] = 0
        a = {"temperature": u}
    elif op == "events":
        digest = p.get("dataset_hash")
        if digest:
            if not isinstance(digest, str) or len(digest) != 64 or any(c not in "0123456789abcdef" for c in digest):
                raise ValueError("dataset_hash must be SHA-256")
            path = Path(data_root) / "datasets" / f"{digest}.root"
            if hashlib.sha256(path.read_bytes()).hexdigest() != digest:
                raise ValueError("dataset checksum mismatch")
            with uproot.open(path) as root:
                events = root["Events"].arrays(["px1", "py1", "pz1", "E1", "px2", "py2", "pz2", "E2"], library="ak", entry_stop=100000)
            a = {k: ak.to_numpy(events[k]) for k in events.fields}
            meta.update(source="checksum-verified imported event data", content_sha256=digest,
                        license="see import provenance manifest")
        else:
            n = number(p, "n", 5000, 100, 100000, True)
            for i in (1, 2):
                xyz = rng.normal(0, 25, (3, n))
                for j, k in enumerate(("px", "py", "pz")):
                    a[f"{k}{i}"] = xyz[j]
                a[f"E{i}"] = np.sqrt(np.sum(xyz**2, axis=0)+.105658**2)
            meta.update(source="deterministic synthetic particle events; not CERN observations", license="MIT")
    elif op == "select":
        events = ak.Array(a)
        cut = number(p, "pt_min", 10, 0, 1000)
        mask = (np.hypot(events.px1, events.py1) > cut) & (np.hypot(events.px2, events.py2) > cut)
        a = {k: ak.to_numpy(events[k][mask]) for k in events.fields}
    elif op == "particle_features":
        a = {"mass": np.sqrt(np.maximum(0, (a["E1"]+a["E2"])**2-sum((a[f"{k}1"]+a[f"{k}2"])**2 for k in ("px", "py", "pz"))))}
    elif op == "histogram":
        low, high = number(p, "mass_min", 0, 0, 1000), number(p, "mass_max", 200, 1, 2000)
        if low >= high:
            raise ValueError("mass_min must be less than mass_max")
        counts, edges = np.histogram(a["mass"], bins=number(p, "bins", 50, 5, 500, True), range=(low, high))
        a = {"counts": counts, "edges": edges}
    return pack(a, meta)
