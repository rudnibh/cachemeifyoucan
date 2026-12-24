"""One CPU task per worker; child processes make cancellation and hard deadlines effective."""
import os
# Configure native thread pools before importing scientific libraries, including
# when multiprocessing imports this module in a fresh child interpreter.
os.environ["OMP_NUM_THREADS"] = "1"
os.environ["OPENBLAS_NUM_THREADS"] = "1"
os.environ["MKL_NUM_THREADS"] = "1"
os.environ["NUMEXPR_NUM_THREADS"] = "1"
import concurrent.futures
import hashlib
import json
import multiprocessing as mp
from pathlib import Path
import re
import resource
import tempfile
import threading
import time
import grpc
from google.protobuf import json_format, struct_pb2
import psutil
import pyarrow.parquet as pq
from workers.operations import execute, fingerprint, REGISTRY

ROOT = Path(os.environ.get("DATA_DIR", "var")).resolve()
ENV, PROVENANCE = fingerprint()
GATE = threading.Lock()


def message(value):
    return json_format.ParseDict(value, struct_pb2.Struct())


def child(payload, pipe):
    output = None
    try:
        # RSS is container-enforced; CPU and output sizes also have application caps.
        resource.setrlimit(resource.RLIMIT_CPU, (300, 301))
        resource.setrlimit(resource.RLIMIT_FSIZE, (128 << 20, 128 << 20))
        inputs = []
        for relative in payload.get("inputs", []):
            path = (ROOT / relative).resolve()
            if not path.is_relative_to(ROOT / "runs") or not path.is_file():
                raise ValueError("invalid input artifact")
            inputs.append(path)
        started, cpu = time.perf_counter(), time.process_time()
        table = execute(payload["operation"], payload["parameters"], inputs, ROOT)
        fd, output = tempfile.mkstemp(prefix="task-", suffix=".parquet", dir=ROOT / "staging")
        os.close(fd)
        pq.write_table(table, output, compression="zstd", version="2.6")
        with open(output, "rb") as stream:
            os.fsync(stream.fileno())
            checksum = hashlib.sha256(stream.read()).hexdigest()
        pipe.send({"path": str(Path(output).relative_to(ROOT)), "checksum": checksum,
                   "compute_seconds": time.perf_counter()-started, "cpu_seconds": time.process_time()-cpu,
                   "size": Path(output).stat().st_size})
    except Exception as exc:
        if output:
            Path(output).unlink(missing_ok=True)
        pipe.send({"error": str(exc)})
    finally:
        pipe.close()


def health(_request, _context):
    return message({"environment": ENV, "provenance": PROVENANCE, "operations": list(REGISTRY),
                    "busy": GATE.locked(), "cpu_percent": psutil.cpu_percent(),
                    "memory_bytes": psutil.Process().memory_info().rss, "available_memory_bytes": psutil.virtual_memory().available})


def run(request, context):
    p = json_format.MessageToDict(request)
    if p.get("environment") != ENV or p.get("version") != "1" or p.get("operation") not in REGISTRY:
        context.abort(grpc.StatusCode.INVALID_ARGUMENT, "operation or environment mismatch")
    if not re.fullmatch(r"[0-9a-f]{64}", p.get("key", "")):
        context.abort(grpc.StatusCode.INVALID_ARGUMENT, "invalid task key")
    while not GATE.acquire(timeout=.1):
        if not context.is_active():
            context.abort(grpc.StatusCode.CANCELLED, "cancelled while queued")
    parent, sender = mp.Pipe(False)
    process = mp.get_context("spawn").Process(target=child, args=(p, sender))
    try:
        process.start()
        sender.close()
        while not parent.poll(.05):
            if not context.is_active():
                context.abort(grpc.StatusCode.CANCELLED, "task cancelled")
            if not process.is_alive():
                context.abort(grpc.StatusCode.INTERNAL, "worker child exited without a result")
        result = parent.recv()
        if "error" in result:
            context.abort(grpc.StatusCode.INVALID_ARGUMENT, result["error"])
        return message(result)
    finally:
        if process.is_alive():
            process.terminate()
        process.join(timeout=2)
        parent.close()
        GATE.release()


def main():
    ROOT.mkdir(parents=True, exist_ok=True)
    (ROOT / "staging").mkdir(exist_ok=True)
    server = grpc.server(concurrent.futures.ThreadPoolExecutor(max_workers=8), options=[("grpc.max_receive_message_length", 4 << 20)])
    handlers = {name: grpc.unary_unary_rpc_method_handler(fn, request_deserializer=struct_pb2.Struct.FromString,
                                                        response_serializer=struct_pb2.Struct.SerializeToString)
                for name, fn in {"Health": health, "Execute": run}.items()}
    server.add_generic_rpc_handlers((grpc.method_handlers_generic_handler("cachemeifyoucan.Worker", handlers),))
    server.add_insecure_port(os.environ.get("WORKER_LISTEN", "127.0.0.1:50051"))
    server.start()
    print(json.dumps({"worker": "ready", "environment": ENV}), flush=True)
    try:
        server.wait_for_termination()
    except KeyboardInterrupt:
        server.stop(5).wait()


if __name__ == "__main__":
    main()
