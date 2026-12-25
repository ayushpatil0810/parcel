# HTTP API contract (v1)

Use standard net/http, JSON, UTC RFC3339 timestamps, UUID IDs, versioned routes and bounded request/response bodies. Use JSON errors consistently and request IDs. Keep an OpenAPI contract in docs/openapi.yaml once the routes are implemented; update its schemas/examples alongside tests. Do not expose unfinished endpoints as working.

## Routes
| Method | Path | Behavior | Success |
|---|---|---|---|
| POST | /api/v1/jobs | Submit durable job, idempotent if key supplied | 201 new; 200 duplicate |
| GET | /api/v1/jobs/{id} | Inspect job | 200 |
| GET | /api/v1/jobs | Filter/list with cursor | 200 |
| POST | /api/v1/jobs/{id}/cancel | Cancel pending or request running cancellation | 200 immediate/already cancelled; 202 running |
| POST | /api/v1/jobs/{id}/retry | Replay dead-letter as new job | 201 new; 200 duplicate |
| GET | /api/v1/jobs/{id}/attempts | Paginated attempt history | 200 |
| GET | /api/v1/queues | Queue counts and oldest due age | 200 |
| GET | /api/v1/workers | Worker list and derived liveness | 200 |
| GET | /healthz | Process liveness (no DB call) | 200 |
| GET | /readyz | Bounded DB and readiness check | 200 / 503 |
| GET | /metrics | Prometheus exposition (private ops listener) | 200 |

## Submit example
```json
{
  "type": "generate_report",
  "queue": "default",
  "payload": {"report_id":"r-123"},
  "priority": 5,
  "max_attempts": 3,
  "timeout_seconds": 60,
  "run_at": "2027-01-01T12:00:00Z",
  "idempotency_key": "report-r-123"
}
```
Required: type, payload (JSON object). Defaults: queue=default, priority=5, max_attempts=3, timeout_seconds=60, run_at=DB now. Type/queue 1..64 characters, letters/digits/underscore/dash/dot only; restrict priority 0..9, max_attempts 1..25, timeout 1..3600; idempotency_key optional 1..128 characters. Reject unknown fields, trailing JSON and malformed/non-object payload. Limit HTTP body 256 KiB, normalized payload 128 KiB, result 128 KiB, stored error summary 2 KiB with safe truncation. A run_at in the past is immediately eligible; optional future schedule limit 365 days. Clearly document all defaults.

Response example (illustrative):
```json
{
  "id":"550e8400-e29b-41d4-a716-446655440000",
  "type":"generate_report",
  "queue":"default",
  "status":"pending",
  "priority":5,
  "attempts":0,
  "max_attempts":3,
  "timeout_seconds":60,
  "run_at":"2027-01-01T12:00:00Z",
  "created_at":"2027-01-01T11:59:00Z",
  "updated_at":"2027-01-01T11:59:00Z",
  "completed_at":null,
  "cancel_requested_at":null,
  "last_error":null,
  "result":null,
  "replay_of":null
}
```
Return Location header to resource for new enqueue/replay. Exclude payload and raw result from listing; detail endpoint may return payload/result only to authenticated trusted operators. Never return lease token or fingerprint. Never expose raw internal DB errors. Replay body contains idempotency_key (required). Fingerprint replay operation + original ID, and use a separate uniqueness scope (e.g. replay_request_key on new row, unique with replay_of). Do not collide with ordinary enqueue keys.

## Pagination
Jobs list filters: queue, status, type; optional limit default 50 max 100; cursor encodes last (created_at,id) ordered descending. Validate cursor and filter types; do not offset-scan unbounded rows. Response `{"items":[...],"next_cursor":null}`. Attempt history sorted by attempt_number, paginated. Queue/worker endpoints use bounded pages; derive counts via controlled queries/metrics, not expensive per-row loops.

## Error format
```json
{"error":{"code":"invalid_request","message":"priority must be between 0 and 9","request_id":"..."}}
```
400 invalid body/parameters; 401 absent/invalid auth; 403 disallowed action if roles introduced; 404 unknown resource; 409 idempotency mismatch or invalid terminal transition; 413 oversized request; 415 non-JSON submit/replay; 429 configured rate limit if implemented; 500 unexpected; 503 DB unavailable/readiness. 405 for unsupported method with Allow header. Map typed domain errors without leaking internal details. Attach a bounded request ID to response headers and log correlation.

## Security boundary
V1 assumes one trusted deployment, not public multi-tenancy. Require a configured bearer token for /api/v1/* outside explicit local development mode; compare safely, do not log it, fail startup if insecure mode selected with non-loopback bind unless explicitly opted into container-local dev exposure. Document reverse-proxy TLS and private metrics/readiness access. Default local examples use environment variables; no committed real secrets. Use fixed handler registry (no arbitrary execution), request timeout, server header timeout, body limits, validated content type, bounded DB pool. If webhook example is included, use a trusted configured endpoint, not arbitrary payload URLs, or design SSRF protections first. No browser dashboard exposing secrets in JavaScript.

## Client usage
Provide curl examples and Go/TS/Python submission examples. Clients set request timeout, retry transient failures only with stable idempotency key, and handle 409 explicitly. Producer SDKs do not execute jobs; Go handlers are compiled/deployed separately. Validate actual examples against the running service.
