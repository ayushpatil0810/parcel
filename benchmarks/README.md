# TaskForge benchmark report

Run from the repository root with the pinned Go toolchain, Python, and Docker Compose.

```sh
python benchmarks/run.py --jobs 500 --repeat 3
```

The harness builds the real API, worker, and migration commands, starts an isolated PostgreSQL 17.12 Compose project, and creates a fresh database for each trial. It checks PostgreSQL durability settings. It runs native API and worker processes on the host. The default scenarios use 1, 2, 4, or 8 worker processes and cover 1, 8, and 32 slots per process.

The no-op workload submits `{}` to the trusted `noop` handler. The I/O workload submits the same payload to `fetch_report`, which performs a GET against a fixed loopback fixture. The fixture responds with a small JSON report after 5 ms. Producers use eight concurrent persistent HTTP connections and stable submission keys. Timing starts after readiness checks, with an empty queue and zero warm-up jobs.

The JSON output has one raw row per trial. Enqueue percentiles use observed submission round-trip time and nearest-rank quantiles. End-to-end throughput divides unique terminal jobs and committed attempts by wall time from the beginning of submission to observed completion. Mean dispatch delay and due-to-claim queue wait come from the worker metrics. The harness reconciles outcomes with SQL and captures API and worker CPU consumed during the run, their summed resident memory at finish, and PostgreSQL connections at finish.

Run a smaller sanity check with `python benchmarks/run.py --jobs 20 --repeat 1 --scenarios 1x1`. The default output directory is `bin/`. Use `--output` to save a run under a different filename.

## Environment

Measured on December 25, 2026, on Windows 11 Home, build 26300, with an Intel Core i5-13450HX, 10 cores, 16 logical processors, and 23.8 GiB of visible host memory. The API and workers used Go 1.27.4 for Windows amd64. The driver used Python 3.14.7. PostgreSQL 17.12 ran in Docker Desktop with engine 29.10.1, 16 VM CPUs, and 11.6 GiB of VM memory. PostgreSQL used 128 MiB of shared buffers, 100 maximum connections, `fsync=on`, and `synchronous_commit=on`. Each service pool was capped at eight connections. Workers used a 20 ms poll interval. The driver checked terminal counts every 50 ms.

## Repeated 500-job trials

Each cell shows the median terminal jobs per second with the observed minimum and maximum across three trials. The fixed HTTP fixture used Python's default five-entry listen backlog.

| Worker processes × slots | No-op jobs/s | Fixed I/O jobs/s | No-op enqueue p50/p95/p99, ms | Fixed I/O enqueue p50/p95/p99, ms | I/O retries across three trials |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1 × 1 | 145.0 (144.8–179.0) | 53.7 (53.3–54.8) | 2.85 / 5.39 / 17.23 | 3.04 / 5.55 / 23.97 | 0 |
| 1 × 8 | 790.0 (701.4–1,028.5) | 455.0 (408.5–486.4) | 3.07 / 5.05 / 24.18 | 3.42 / 5.87 / 26.74 | 0 |
| 2 × 8 | 1,166.7 (1,148.2–1,265.4) | 823.8 (741.1–856.1) | 4.12 / 7.42 / 26.70 | 4.22 / 6.92 / 16.09 | 0 |
| 4 × 8 | 1,210.1 (1,192.8–1,226.3) | 528.2 (494.2–1,128.5) | 5.17 / 9.64 / 16.72 | 5.42 / 8.89 / 15.34 | 19 |
| 8 × 8 | 1,132.7 (1,096.5–1,142.7) | 476.2 (469.2–478.3) | 5.94 / 11.39 / 17.26 | 4.59 / 7.12 / 16.72 | 32 |
| 1 × 32 | 1,012.7 (878.9–1,034.8) | 461.8 (420.5–473.4) | 3.22 / 5.26 / 14.65 | 3.05 / 4.79 / 18.30 | 11 |

All 18,000 jobs succeeded. PostgreSQL recorded 18,062 attempts and 62 retries. There were zero dead-letter jobs, cancellations, observed database errors, and submission retries. At 4 × 8, the median no-op trial averaged 3.6 ms of queue wait and 0.028 ms from claim return to handler dispatch. Its median end-of-run connection count was 40 and summed service RSS was 94.0 MiB. At 8 × 8 those resource readings rose to 72 connections and 165.0 MiB, while median throughput fell. Per-trial timings, attempts per second, CPU, RSS, and connection values are in the [matrix data](evidence/matrix.json).

## 100,000-job no-op trial

Four workers with eight slots each completed all 100,000 jobs in 49.052 seconds, or **2,038.6 jobs/s**. There were 100,000 attempts, zero retries, and zero observed database errors. Enqueue p50/p95/p99 was 3.70/5.31/6.44 ms. Mean queue wait was 2.90 ms and mean dispatch delay was 0.017 ms. API and worker processes consumed 103.55 CPU seconds, had a summed RSS of 202.6 MiB at finish, and left 40 PostgreSQL connections open. This was one sustained trial. The [raw volume result](evidence/volume.json) records its measurement window.

```sh
python benchmarks/run.py --jobs 100000 --repeat 1 --scenarios 4x8 --workload noop
```

## Fixed I/O fixture backlog

The nine repeated high-concurrency I/O trials below increased the loopback fixture's listen backlog from 5 to 128. They submitted 4,500 jobs, all of which succeeded in one attempt. The 62 retries seen in the matching baseline trials fell to zero. The service and workload settings were held fixed while changing the fixture backlog. [Backlog experiment data](evidence/io-backlog-128.json)

| Worker processes × slots | Baseline median jobs/s | Backlog 128 median jobs/s | Backlog 128 range |
| --- | ---: | ---: | ---: |
| 4 × 8 | 528.2 | 1,305.3 | 1,263.1–1,326.9 |
| 8 × 8 | 476.2 | 1,263.3 | 1,207.2–1,396.4 |
| 1 × 32 | 461.8 | 1,113.6 | 1,088.3–1,150.4 |

```sh
python benchmarks/run.py --jobs 500 --repeat 3 --scenarios 4x8,8x8,1x32 \
  --workload fetch_report --fixture-backlog 128
```

The experiment shows how downstream socket capacity changes observed queue throughput. The no-op trials also showed diminishing returns above four eight-slot workers on this host. A next controlled comparison would vary pool limits and record claim and finalization time under the same backlog and producer load.

## Claim query plan

The disposable SQL fixture populated 20,000 terminal jobs, 200 due jobs, and 100 future jobs on a different queue. PostgreSQL used a bitmap scan on `jobs_claim_idx`, sorted the eligible rows by priority and schedule, then locked one row. The measured statement took 0.156 ms with nine shared buffer hits. The sort is a candidate for comparison under larger due backlogs. The fixture rolled back and left zero rows. [SQL fixture](claim_plan.sql) · [Captured plan](evidence/claim-plan.txt)

## Recovery drill

A separate Compose run measured 7.487 seconds from issuing the worker kill to observing a succeeded job. The drill used a 4-second lease, 250 ms recovery interval, and a 3.5-second report handler. The interval includes container replacement, retry delay, and re-execution. The first attempt was `lease_expired` and the replacement worker succeeded. [Recovery data](evidence/crash.json)
