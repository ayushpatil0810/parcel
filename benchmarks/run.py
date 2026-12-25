"""Benchmark Parcel's HTTP API and worker processes on an isolated PostgreSQL instance."""

import argparse
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack, closing, contextmanager
from datetime import datetime, timezone
from http.client import HTTPConnection, HTTPException
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import math
import os
from pathlib import Path
import platform
import secrets
import socket
import subprocess
import tempfile
import threading
import time
from urllib.error import HTTPError, URLError
from urllib.parse import urlsplit
from urllib.request import ProxyHandler, Request, build_opener
from uuid import uuid4


ROOT = Path(__file__).resolve().parents[1]
FIXTURE_DELAY_SECONDS = 0.005
PRODUCERS = 8
QUEUE_POLL_SECONDS = 0.05
SCENARIOS = "1x1,1x8,2x8,4x8,8x8,1x32"


def run(*command, env=None, capture=False):
    result = subprocess.run(
        command, cwd=ROOT, env=env, check=True, text=True,
        capture_output=capture, timeout=240,
    )
    return result.stdout.strip() if capture else ""


def ports(count):
    with ExitStack() as stack:
        sockets = [stack.enter_context(socket.socket()) for _ in range(count)]
        for listener in sockets:
            listener.bind(("127.0.0.1", 0))
        return [listener.getsockname()[1] for listener in sockets]


class Database:
    def __init__(self):
        self.project = "parcel-bench-" + uuid4().hex[:10]
        self.port = ports(1)[0]
        self.env = os.environ | {
            "PARCEL_DB_PORT": str(self.port),
            "PARCEL_POSTGRES_DB": "parcel",
            "PARCEL_POSTGRES_USER": "parcel",
            "PARCEL_POSTGRES_PASSWORD": "parcel_local",
        }

    def compose(self, *args, capture=False):
        return run("docker", "compose", "-p", self.project, *args, env=self.env, capture=capture)

    def sql(self, query, database="postgres"):
        return self.compose(
            "exec", "-T", "postgres", "psql", "-XAt", "-v", "ON_ERROR_STOP=1",
            "-U", "parcel", "-d", database, "-c", query, capture=True,
        )

    @contextmanager
    def isolated_database(self):
        name = "parcel_bench_" + uuid4().hex
        self.compose("exec", "-T", "postgres", "createdb", "-U", "parcel", name)
        try:
            yield name, f"postgres://parcel:parcel_local@127.0.0.1:{self.port}/{name}?sslmode=disable"
        finally:
            self.compose("exec", "-T", "postgres", "dropdb", "-U", "parcel", name)


class ReportFixture(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def handle(self):
        try:
            super().handle()
        except (ConnectionResetError, BrokenPipeError):
            # An exiting worker can close a pooled fixture connection abruptly.
            self.close_connection = True

    def log_message(self, format, *args):
        pass

    def do_GET(self):
        if self.path != "/report":
            self.send_error(404)
            return
        time.sleep(FIXTURE_DELAY_SECONDS)
        body = b'{"report_id":"benchmark","count":3,"total":16}'
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


class ReportServer(ThreadingHTTPServer):
    def __init__(self, backlog):
        self.request_queue_size = backlog
        super().__init__(("127.0.0.1", 0), ReportFixture)


def request(url, token=None, payload=None):
    headers = {}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    if payload is not None:
        headers["Content-Type"] = "application/json"
    req = Request(url, data=payload, headers=headers)
    opener = build_opener(ProxyHandler({}))
    try:
        response = opener.open(req, timeout=6)
    except HTTPError as error:
        response = error
    with response:
        return response.status, response.read(256 << 10)


def wait_ready(origins, processes):
    deadline = time.monotonic() + 15
    for origin in origins:
        while time.monotonic() < deadline:
            if any(process.poll() is not None for process in processes):
                raise RuntimeError("A benchmark process exited before becoming ready")
            try:
                if request(origin + "/readyz")[0] == 200:
                    break
            except (URLError, TimeoutError):
                pass
            time.sleep(0.05)
        else:
            raise RuntimeError("Benchmark processes did not become ready")


@contextmanager
def services(binaries, env, worker_count):
    api, api_ops, *worker_ops = ports(worker_count + 2)
    processes = []
    definitions = [
        ("server", api_ops, {"HTTP_ADDR": f"127.0.0.1:{api}", "METRICS_DB_AGGREGATES": "false"}),
        *[("worker", port, {}) for port in worker_ops],
    ]
    with ExitStack() as resources:
        try:
            for name, ops, overrides in definitions:
                log = resources.enter_context(tempfile.TemporaryFile(mode="w+b"))
                process = subprocess.Popen(
                    [str(binaries[name])], cwd=ROOT,
                    env=env | overrides | {"METRICS_ADDR": f"127.0.0.1:{ops}"},
                    stdout=subprocess.DEVNULL, stderr=log,
                    creationflags=subprocess.CREATE_NO_WINDOW if os.name == "nt" else 0,
                )
                processes.append(process)
            operations = [f"http://127.0.0.1:{port}" for port in [api_ops, *worker_ops]]
            wait_ready(operations, processes)
            yield f"http://127.0.0.1:{api}", operations
        finally:
            for process in processes:
                if process.poll() is None:
                    process.kill()
            for process in processes:
                process.wait(timeout=10)


def scrape(origins):
    sums = {}
    for origin in origins:
        status, data = request(origin + "/metrics")
        if status != 200:
            raise RuntimeError(f"Metrics scrape returned HTTP {status}")
        for line in data.decode().splitlines():
            if not line or line.startswith("#"):
                continue
            name, value = line.rsplit(" ", 1)
            sums[name] = sums.get(name, 0.0) + float(value)
    return sums


def enqueue(connection, token, workload, number):
    data = json.dumps(
        {"type": workload, "payload": {}, "idempotency_key": f"bench-{number}"},
        separators=(",", ":"),
    ).encode()
    start = time.perf_counter()
    status = None
    for attempts in range(1, 3):
        try:
            connection.request("POST", "/api/v1/jobs", data, {
                "Authorization": f"Bearer {token}", "Content-Type": "application/json",
            })
            response = connection.getresponse()
            status = response.status
            response.read(256 << 10)
        except (OSError, HTTPException):
            connection.close()
            continue
        if status in {200, 201}:
            return 1000 * (time.perf_counter() - start), attempts - 1
        if status not in {500, 502, 503, 504}:
            break
    raise RuntimeError(f"Benchmark submission returned HTTP {status} after {attempts} request(s)")


def producer(origin, token, workload, first, count):
    url = urlsplit(origin)
    with closing(HTTPConnection(url.hostname, url.port, timeout=6)) as connection:
        return [enqueue(connection, token, workload, number) for number in range(first, count, PRODUCERS)]


def wait_finished(origin, token, jobs):
    deadline = time.monotonic() + max(60, jobs / 20)
    while time.monotonic() < deadline:
        status, payload = request(origin + "/api/v1/queues?limit=1", token)
        if status != 200:
            raise RuntimeError(f"Queue observation returned HTTP {status}")
        rows = json.loads(payload)["items"]
        if rows:
            row = rows[0]
            if row["succeeded"] + row["dead_letter"] + row["cancelled"] == jobs:
                return
        time.sleep(QUEUE_POLL_SECONDS)
    raise RuntimeError("Benchmark jobs did not reach terminal states")


def quantiles(values):
    ordered = sorted(values)
    return {
        f"p{percentile}": ordered[math.ceil(len(ordered) * percentile / 100) - 1]
        for percentile in [50, 95, 99]
    }


def benchmark(database, binaries, fixture, job_count, workload, workers, slots, repeat):
    with database.isolated_database() as (name, connection):
        token = secrets.token_urlsafe(24)
        env = os.environ | {
            "DATABASE_URL": connection, "API_TOKEN": token, "WORKER_CONCURRENCY": str(slots),
            "WORKER_QUEUES": "default", "LOG_LEVEL": "warn", "POLL_INTERVAL": "20ms",
            "DEV_INSECURE": "false", "LEASE_TTL": "30s", "LEASE_RENEW_INTERVAL": "10s",
            "DB_QUERY_TIMEOUT": "3s", "DB_MAX_CONNS": "8", "REPORT_SOURCE_URL": fixture,
            "HTTP_REQUEST_TIMEOUT": "5s",
        }
        run(str(binaries["migrate"]), env=env, capture=True)
        with services(binaries, env, workers) as (origin, operations):
            baseline = scrape(operations)
            start = time.perf_counter()
            with ThreadPoolExecutor(max_workers=PRODUCERS) as producers:
                results = producers.map(
                    lambda first: producer(origin, token, workload, first, job_count),
                    range(min(PRODUCERS, job_count)),
                )
                requests = [sample for batch in results for sample in batch]
            enqueue_seconds = time.perf_counter() - start
            wait_finished(origin, token, job_count)
            elapsed = time.perf_counter() - start
            metrics = scrape(operations)
            connections = int(database.sql(
                f"SELECT count(*) FROM pg_stat_activity WHERE datname = '{name}'"
            ))
            counts = json.loads(database.sql("""
                SELECT json_build_object(
                    'jobs', count(*),
                    'succeeded', count(*) FILTER (WHERE status = 'succeeded'),
                    'dead_letter', count(*) FILTER (WHERE status = 'dead_letter'),
                    'cancelled', count(*) FILTER (WHERE status = 'cancelled'),
                    'attempts', (SELECT count(*) FROM parcel.job_attempts),
                    'retries', (SELECT count(*) FROM parcel.job_attempts WHERE outcome = 'retry')
                ) FROM parcel.jobs
                """, name))

            completed = counts["succeeded"] + counts["dead_letter"] + counts["cancelled"]
            if counts["jobs"] != job_count or completed != job_count:
                raise RuntimeError(f"Database counts do not reconcile: {counts}")
            cpu = "process_cpu_seconds_total"
            rss = "process_resident_memory_bytes"
            dispatch = "parcel_job_dispatch_delay_seconds"
            wait = "parcel_job_queue_wait_seconds"
            return {
                "workload": workload, "workers": workers, "slots_per_worker": slots, "repeat": repeat,
                "queue_payload_bytes": 2, "enqueue_seconds": enqueue_seconds, "end_to_end_seconds": elapsed,
                "enqueue_ms": quantiles([duration for duration, _ in requests]),
                "enqueue_request_retries": sum(retries for _, retries in requests),
                "terminal_per_second": completed / elapsed,
                "attempts_per_second": counts["attempts"] / elapsed,
                "mean_dispatch_ms": 1000 * metrics[dispatch + "_sum"] / metrics[dispatch + "_count"],
                "mean_queue_wait_ms": 1000 * metrics[wait + "_sum"] / metrics[wait + "_count"],
                "service_cpu_seconds": metrics[cpu] - baseline[cpu], "service_rss_bytes": int(metrics[rss]),
                "db_connections_at_finish": connections,
                "db_errors": int(metrics["parcel_db_errors_total"]),
                **counts,
            }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--jobs", type=int, default=500)
    parser.add_argument("--repeat", type=int, default=3)
    parser.add_argument("--scenarios", default=SCENARIOS)
    parser.add_argument("--workload", choices=["both", "noop", "fetch_report"], default="both")
    parser.add_argument("--fixture-backlog", type=int, default=5)
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    try:
        scenarios = [tuple(map(int, value.split("x"))) for value in args.scenarios.split(",")]
        if any(len(s) != 2 or not 1 <= s[0] <= 8 or not 1 <= s[1] <= 32 for s in scenarios):
            raise ValueError
    except ValueError:
        parser.error("scenarios must be workerxslots pairs, with up to 8 workers and 32 slots each")
    if not 1 <= args.jobs <= 100000 or not 1 <= args.repeat <= 10:
        parser.error("jobs must be 1 to 100000 and repeat must be 1 to 10")
    if not 1 <= args.fixture_backlog <= 512:
        parser.error("fixture backlog must be 1 to 512")

    output = args.output or ROOT / "bin" / f"benchmark-{uuid4().hex[:10]}.json"
    output.parent.mkdir(parents=True, exist_ok=True)
    with output.open("x", encoding="utf-8", newline="\n") as report, tempfile.TemporaryDirectory(prefix="parcel-bench-") as build:
        suffix = ".exe" if os.name == "nt" else ""
        binaries = {name: Path(build) / (name + suffix) for name in ("server", "worker", "migrate")}
        run("go", "build", "-o", build, "./cmd/server", "./cmd/worker", "./cmd/migrate")

        database = Database()
        try:
            database.compose("up", "-d", "--wait", "--wait-timeout", "60", "postgres")
            settings = json.loads(database.sql("""
                SELECT json_object_agg(name, setting) FROM pg_settings
                WHERE name IN ('server_version', 'fsync', 'synchronous_commit', 'max_connections', 'shared_buffers')
                """))
            if settings["fsync"] != "on" or settings["synchronous_commit"] != "on":
                raise RuntimeError("Benchmark requires PostgreSQL durability settings")
            document = {
                "recorded_at_utc": datetime.now(timezone.utc).isoformat(),
                "host_os": platform.platform(), "host_cpu_count": os.cpu_count(), "python": platform.python_version(),
                "go": run("go", "version", capture=True), "postgres": settings,
                "producer_concurrency": PRODUCERS, "queue_poll_seconds": QUEUE_POLL_SECONDS,
                "io_fixture_delay_seconds": FIXTURE_DELAY_SECONDS, "max_db_connections_per_service": 8,
                "io_fixture_backlog": args.fixture_backlog,
                "runs": [],
            }
            workloads = ("noop", "fetch_report") if args.workload == "both" else (args.workload,)
            with ReportServer(args.fixture_backlog) as fixture:
                thread = threading.Thread(target=fixture.serve_forever, daemon=True)
                thread.start()
                source = f"http://127.0.0.1:{fixture.server_port}/report"
                try:
                    for workload in workloads:
                        for workers, slots in scenarios:
                            for repeat in range(1, args.repeat + 1):
                                record = benchmark(database, binaries, source, args.jobs, workload, workers, slots, repeat)
                                document["runs"].append(record)
                                report.seek(0)
                                json.dump(document, report, indent=2, allow_nan=False)
                                report.write("\n")
                                report.truncate()
                                report.flush()
                                print(f"{workload} {workers}x{slots} run {repeat}: "
                                      f"{record['terminal_per_second']:.1f} terminal jobs/s", flush=True)
                finally:
                    fixture.shutdown()
                    thread.join(timeout=5)
        finally:
            database.compose("down", "--volumes")
    print(f"Results written to {output}")


if __name__ == "__main__":
    main()
