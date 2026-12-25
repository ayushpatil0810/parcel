# Benchmark protocol

Run from the repository root with the pinned Go toolchain, Python, and Docker Compose.

```sh
python benchmarks/run.py --jobs 500 --repeat 3
```

The harness builds the real API, worker, and migration commands, starts an isolated PostgreSQL 17.12 Compose project, and creates a fresh database for each trial. It checks PostgreSQL durability settings. It runs native API and worker processes on the host. The default scenarios use 1, 2, 4, or 8 worker processes and cover 1, 8, and 32 slots per process.

The no-op workload submits `{}` to the trusted `noop` handler. The I/O workload submits the same payload to `fetch_report`, which performs a GET against a fixed loopback fixture. The fixture responds with a small JSON report after 5 ms. Producers use eight concurrent persistent HTTP connections and stable submission keys. Timing starts after readiness checks, with an empty queue and zero warm-up jobs.

The JSON output has one raw row per trial. Enqueue percentiles use observed submission round-trip time and nearest-rank quantiles. End-to-end throughput divides unique terminal jobs and committed attempts by wall time from the beginning of submission to observed completion. Mean dispatch delay and due-to-claim queue wait come from the worker metrics. The harness reconciles outcomes with SQL and captures API and worker CPU consumed during the run, their summed resident memory at finish, and PostgreSQL connections at finish.

Run a smaller sanity check with `python benchmarks/run.py --jobs 20 --repeat 1 --scenarios 1x1`. The default output directory is `bin/`. Use `--output` to save a run under a different filename.
