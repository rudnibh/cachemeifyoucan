SHELL := /bin/bash
PYTHON := .venv/bin/python
.PHONY: setup build dev demo test integration lint e2e benchmark-quick benchmark-full figures report paper clean
setup:
	uv venv --python python3 .venv
	uv pip sync --require-hashes --python $(PYTHON) workers/requirements.lock
	go mod download
	npm --prefix frontend ci
	$(MAKE) build
build:
	mkdir -p bin
	go build -o bin/server ./cmd/server
	go build -o bin/cachectl ./cmd/cachectl
	go build -o bin/replay ./cmd/replay
	npm --prefix frontend run build
dev:
	$(PYTHON) scripts/dev.py
demo:
	$(PYTHON) scripts/demo.py
test:
	go test -race ./...
	OMP_NUM_THREADS=1 OPENBLAS_NUM_THREADS=1 MKL_NUM_THREADS=1 $(PYTHON) -m pytest -q tests
integration:
	$(PYTHON) scripts/integration.py
lint:
	test -z "$$(gofmt -l cmd internal)"
	go vet ./...
	.venv/bin/ruff check workers benchmarks scripts tests
	npm --prefix frontend run lint
e2e:
	cd frontend && npm run test:e2e
benchmark-quick:
	OMP_NUM_THREADS=1 OPENBLAS_NUM_THREADS=1 MKL_NUM_THREADS=1 $(PYTHON) -m benchmarks.run --policies none,lru,adaptive --count 3 --repeats 3 --budget 2097152
benchmark-full:
	OMP_NUM_THREADS=1 OPENBLAS_NUM_THREADS=1 MKL_NUM_THREADS=1 $(PYTHON) -m benchmarks.run --count 12 --repeats 5 --budgets 262144,1048576,4194304,16777216 --output research/results/full.json
figures:
	$(PYTHON) scripts/figures.py
report:
	$(PYTHON) -m scripts.report --input research/results/validated
	$(PYTHON) scripts/figures.py --input research/results/validated/real-sweep.json
	$(PYTHON) scripts/figures.py --input research/results/validated/simulation-shift.json --output research/figures/simulation-shift
paper:
	cd research/paper && pdflatex -interaction=nonstopmode -halt-on-error main.tex
clean:
	$(PYTHON) scripts/clean.py
