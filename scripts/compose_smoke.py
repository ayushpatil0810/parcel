"""Run the Parcel deployment and failure drills in a disposable Compose project."""

import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import time
from contextlib import ExitStack
from urllib.error import HTTPError
from urllib.request import ProxyHandler, Request, build_opener
from uuid import uuid4


ROOT = Path(__file__).resolve().parents[1]


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def wait_for(description, condition, timeout=20):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        result = condition()
        if result:
            return result
        time.sleep(0.1)
    raise RuntimeError(f"Timed out waiting for {description}")


class Stack:
    def __init__(self):
        self.project = f"parcel-smoke-{uuid4().hex[:10]}"
        self.token = secrets.token_urlsafe(24)
        self.http = build_opener(ProxyHandler({}))
        with ExitStack() as sockets:
            listeners = [sockets.enter_context(socket.socket()) for _ in range(3)]
            for listener in listeners:
                listener.bind(("127.0.0.1", 0))
            api, metrics, postgres = [listener.getsockname()[1] for listener in listeners]
        self.origin = f"http://127.0.0.1:{api}"
        self.metrics = f"http://127.0.0.1:{metrics}"
        self.env = os.environ | {
            "PARCEL_HTTP_PORT": str(api),
            "PARCEL_METRICS_PORT": str(metrics),
            "PARCEL_DB_PORT": str(postgres),
            "PARCEL_DATABASE_URL": "postgres://parcel:parcel_local@postgres:5432/parcel?sslmode=disable",
            "PARCEL_POSTGRES_DB": "parcel",
            "PARCEL_POSTGRES_USER": "parcel",
            "PARCEL_POSTGRES_PASSWORD": "parcel_local",
            "PARCEL_API_TOKEN": self.token,
            "PARCEL_LOG_LEVEL": "info",
            "PARCEL_WORKER_QUEUES": "default",
            "PARCEL_WORKER_CONCURRENCY": "1",
            "PARCEL_DB_QUERY_TIMEOUT": "300ms",
            "PARCEL_DB_MAX_CONNS": "8",
            "PARCEL_LEASE_TTL": "4s",
            "PARCEL_LEASE_RENEW_INTERVAL": "1s",
            "PARCEL_POLL_INTERVAL": "25ms",
            "PARCEL_RECOVERY_INTERVAL": "250ms",
            "PARCEL_RETRY_BASE": "200ms",
            "PARCEL_RETRY_CAP": "1s",
        }

    def compose(self, *args, capture=False):
        completed = subprocess.run(
            ["docker", "compose", "-p", self.project, *args],
            cwd=ROOT, env=self.env, check=True, text=True, capture_output=capture, timeout=240,
        )
        return completed.stdout if capture else ""

    def request(self, path, method="GET", body=None, ops=False):
        headers = {"Authorization": f"Bearer {self.token}"} if not ops else {}
        if body is not None:
            headers["Content-Type"] = "application/json"
        data = json.dumps(body).encode() if body is not None else None
        origin = self.metrics if ops else self.origin
        request = Request(origin + path, method=method, data=data, headers=headers)
        try:
            response = self.http.open(request, timeout=3)
        except HTTPError as error:
            response = error
        with response:
            body_text = response.read(512 << 10).decode()
            if response.headers.get_content_type() == "application/json":
                return response.status, json.loads(body_text)
            return response.status, body_text

    def submit(self, key, delay, timeout_seconds=10, attempts=3):
        status, body = self.request("/api/v1/jobs", "POST", {
            "type": "generate_report",
            "payload": {"report_id": "private-smoke-payload", "values": [3, 5, 8], "delay_ms": delay},
            "idempotency_key": key,
            "timeout_seconds": timeout_seconds,
            "max_attempts": attempts,
        })
        require(status == 201, f"Submission returned HTTP {status}")
        return body["id"]

    def job(self, job_id):
        status, body = self.request(f"/api/v1/jobs/{job_id}")
        require(status == 200, f"Inspection returned HTTP {status}")
        return body

    def history(self, job_id):
        status, body = self.request(f"/api/v1/jobs/{job_id}/attempts")
        require(status == 200, f"Attempt history returned HTTP {status}")
        return body["items"]

    def wait_job(self, job_id, status):
        def matches():
            job = self.job(job_id)
            if job["status"] == status:
                return job
            require(job["status"] not in {"succeeded", "dead_letter", "cancelled"},
                    f"Expected {status}, found terminal state {job['status']}")
            return None

        return wait_for(f"job to become {status}", matches)


def verify(stack):
    stack.compose("config", "--quiet")
    stack.compose("up", "-d", "--build", "--wait", "--wait-timeout", "120", "--scale", "worker=2")
    require(len(stack.compose("ps", "-q", "worker", capture=True).splitlines()) == 2, "Expected two worker containers")

    jobs = [stack.submit(f"scale-{number}", 150) for number in range(12)]
    owners = set()
    for job_id in jobs:
        job = stack.wait_job(job_id, "succeeded")
        history = stack.history(job_id)
        require(job["result"]["total"] == 16 and [a["outcome"] for a in history] == ["succeeded"],
                "Scaled execution returned a wrong result or attempt count")
        owners.add(history[0]["worker_id"])
    require(len(owners) == 2, "Both worker processes must execute jobs")
    print("Scale: two worker processes completed 12 jobs with one attempt each.", flush=True)

    failed = stack.submit("retry", 2500, timeout_seconds=1, attempts=2)
    stack.wait_job(failed, "dead_letter")
    require([attempt["outcome"] for attempt in stack.history(failed)] == ["retry", "dead_letter"],
            "Timeout did not use the retry budget")
    print("Retry: timeout scheduled one retry and exhausted the two-attempt budget.", flush=True)

    stack.compose("up", "-d", "--wait", "--scale", "worker=1", "worker")
    crashed = stack.submit("crash", 3500)
    stack.wait_job(crashed, "running")
    wait_for("worker to enter the claimed attempt", lambda: crashed in stack.compose("logs", "--no-color", "worker", capture=True))
    kill_started = time.perf_counter()
    stack.compose("kill", "worker")
    stack.compose("up", "-d", "--wait", "worker")
    stack.wait_job(crashed, "succeeded")
    kill_to_completion = time.perf_counter() - kill_started
    history = stack.history(crashed)
    require([attempt["outcome"] for attempt in history] == ["lease_expired", "succeeded"] and
            history[0]["worker_id"] != history[1]["worker_id"], "Crash did not recover under a new owner")
    print(f"Crash: a killed worker's expired attempt was recovered by a new process. "
          f"Kill command to observed completion: {kill_to_completion:.3f} seconds.", flush=True)

    draining = stack.submit("drain", 2500)
    stack.wait_job(draining, "running")
    stack.compose("stop", "worker")
    stack.wait_job(draining, "succeeded")
    require([attempt["outcome"] for attempt in stack.history(draining)] == ["succeeded"], "Drain lost a running job")
    require('"msg":"worker draining"' in stack.compose("logs", "--no-color", "worker", capture=True),
            "Worker did not log graceful drain")

    stack.compose("stop", "postgres")
    require(stack.request("/healthz")[0] == 200 and stack.request("/readyz")[0] == 503,
            "Database outage should affect readiness and preserve liveness")
    require(stack.request("/api/v1/jobs", "POST", {"type": "noop", "payload": {}})[0] == 503,
            "Queue should be unavailable during a database outage")
    stack.compose("start", "postgres")
    wait_for("API readiness after PostgreSQL restart", lambda: stack.request("/readyz")[0] == 200)
    require(stack.job(draining)["status"] == "succeeded", "Completed job did not survive the PostgreSQL restart")
    print("Drain and outage: the active attempt finished, readiness dropped, and data survived restart.", flush=True)

    code, scrape = stack.request("/metrics", ops=True)
    require(code == 200 and "parcel_jobs_enqueued_total 15" in scrape and
            'route="/api/v1/jobs/{id}"' in scrape and draining not in scrape, "Unexpected metrics samples or labels")
    require(stack.request("/metrics")[0] == 404, "Metrics appeared on the producer listener")
    logs = stack.compose("logs", "--no-color", capture=True)
    require(stack.token not in logs and "private-smoke-payload" not in logs and "parcel_local@" not in logs,
            "A process log exposed a credential or payload")
    print("Observability: Prometheus metrics stayed private and logs redacted credentials and payloads.", flush=True)


if __name__ == "__main__":
    stack = Stack()
    try:
        verify(stack)
    finally:
        stack.compose("down", "--volumes")
