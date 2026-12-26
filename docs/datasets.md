# Datasets and provenance

Dataset terms are separate from the repository's MIT code license. The default workflows work offline after dependency installation. Scientific operations and environment fingerprints are defined in [workers/operations.py](../workers/operations.py).

## Handwritten digits

The ML workflow uses scikit-learn's bundled `load_digits` dataset: 1,797 examples with 64 pixel features, rather than all 5,620 examples in the original UCI collection. See the [scikit-learn loader documentation](https://scikit-learn.org/1.7/modules/generated/sklearn.datasets.load_digits.html) and [UCI dataset record and citation](https://archive.ics.uci.edu/dataset/80/optical+recognition+of+handwritten+digits). The UCI record identifies the dataset license as CC BY 4.0; preserve dataset attribution when redistributing derived data.

The implementation selects the first requested rows (100–1,797; default 1,500), then performs a seeded, stratified 75/25 train/test split. Scaling and PCA fit training data only. This is the project's experimental split, not a reproduction of the original UCI training/test protocol. Accuracy is a workflow correctness/result metric, not a new classification benchmark claim.

The worker fingerprint includes the actual bundled data and labels checksum, operation-source checksum, scientific library versions, Python/platform information and numerical thread settings. Preserve the workflow parameters and fingerprint with results; equal seeds alone do not promise identical bytes across environments.

## Synthetic workloads

Numerical matrices, signals and particle events are generated from explicit seeds. Synthetic particle events are not collision data or a validated detector simulation. The workflow demonstrates selection, invariant-mass calculations and histogram caching, not a physics discovery.

## Optional CERN educational subset

The importer uses `Dimuon_DoubleMu.csv` from [CERN Open Data record 545](https://opendata.cern.ch/record/545), attributed to Thomas McCauley. The record describes a 2011-derived education/outreach subset, unsuitable for full physics analysis. CERN's [portal terms](https://opendata.web.cern.ch/docs/terms-of-use) make datasets available under CC0. Cite the record in work using these data; no CERN/CMS affiliation or endorsement is implied.

Run the explicit importer from the repository root; workers never fetch arbitrary URLs:

```bash
.venv/bin/python scripts/import_cern.py --rows 10000 --output-root var/datasets
# For an already downloaded source, optionally pin its known checksum:
.venv/bin/python scripts/import_cern.py --csv /path/to/Dimuon_DoubleMu.csv \
  --expected-sha256 KNOWN_SOURCE_SHA256 --output-root var/datasets
```

The script accepts a requested row limit from 100 to 100,000, rejects sources above 64 MiB, checks finite values, and extracts `px1, py1, pz1, E1, px2, py2, pz2, E2`. It writes an `Events` ROOT artifact named by its checksum, a JSON provenance manifest, and a generated workflow whose `dataset_hash` selects that artifact. Copy all three together into the shared data environment. The worker verifies artifact content before reading it. A source shorter than the requested row limit is not padded.

The manifest records source URL/checksum, artifact checksum, actual row count, selected columns, license and Uproot conversion version. Offline files are explicitly marked `user-supplied`, with null source URL and license: a matching schema or user-specified checksum alone cannot establish CERN provenance or licensing. Keep separate source attribution/license evidence for offline files.

ROOT metadata may vary between conversions, so repeated conversion is not promised to produce identical bytes. Preserve the original CSV and the generated artifact/manifest/workflow for exact reruns. Imports use separate temporary directories and clean staging on ordinary failures. Publication uses an atomic rename per file, not a crash-atomic transaction for all three files; inspect incomplete bundles after a crash.

Offline conversion, worker consumption/checksum rejection, concurrent imports, malformed inputs, size bounds and staging cleanup have regression coverage. The download path is tested with a controlled response, not a live CERN download; live validation remains outstanding. See [implementation status](status.md).

## Release validation

A live 1,000-row import completed on 2026-12-26. The downloaded CSV SHA-256 was `58caa45c580f8bcf4b457281c8525a56de0e0b8eb0e0b29e86a9b655a8e64d35`. Use `--expected-sha256` to pin this source revision. ROOT container bytes can differ between conversions; their individual artifact hashes remain recorded.
