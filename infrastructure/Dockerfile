FROM node:22.16.0-bookworm-slim AS frontend
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.24.3-bookworm AS go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /out/server ./cmd/server && \
    CGO_ENABLED=0 go build -trimpath -o /out/cachectl ./cmd/cachectl && \
    CGO_ENABLED=0 go build -trimpath -o /out/replay ./cmd/replay

FROM python:3.12.10-slim-bookworm AS runtime
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 OMP_NUM_THREADS=1 OPENBLAS_NUM_THREADS=1 MKL_NUM_THREADS=1 DATA_DIR=/data PYTHON=python3 REPLAY_BIN=/app/bin/replay
WORKDIR /app
COPY workers/requirements.lock /app/workers/requirements.lock
RUN pip install --no-cache-dir --require-hashes -r workers/requirements.lock && useradd --uid 10001 --create-home cachemeifyoucan && mkdir /data && chown cachemeifyoucan:cachemeifyoucan /data
COPY workers ./workers
COPY benchmarks ./benchmarks
COPY workflows ./workflows
COPY --from=go-build /out/ ./bin/
COPY --from=frontend /src/frontend/dist ./frontend/dist
USER 10001:10001
CMD ["/app/bin/server"]
