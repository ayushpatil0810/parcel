# HTTP API and idempotency

[cmd/server](../cmd/server/main.go) wires a bounded PostgreSQL pool into [api.Server](../internal/api/server.go). The server shapes requests and responses. The store owns the submission uniqueness rule.

1. `Server.ServeHTTP` assigns a request ID, verifies bearer authentication for API routes, and gives the request a deadline.
2. `Server.readJSON` checks the media type, sets a 256 KiB body limit, and decodes one JSON object with known fields.
3. `Server.enqueue` passes domain input to the store. A new job gets HTTP 201 and a `Location` header. A matching repeat gets HTTP 200. Reusing a key with different input gets HTTP 409.
4. `Server.getJob` validates the UUID and builds an explicit response. It includes the authorized job payload and result while keeping internal ownership fields private.

```go
r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
decoder := json.NewDecoder(r.Body)
decoder.DisallowUnknownFields()
```

The handler translates domain errors to JSON with the same request ID as the header. Unexpected database failures get a generic message. The API uses ordinary `net/http` handlers, and the integration tests run those handlers against PostgreSQL.

With the [integration database](../README.md#postgresql-integration-tests), run `go test -count=1 -tags=integration ./internal/api -run TestHTTP`.

## Reading bounded pages

[The page handlers](../internal/api/pages.go) accept at most 100 items and return `next_cursor` only when another row exists. Job and worker cursors encode a timestamp and UUID, so records with equal timestamps still have a stable order. Attempt pages advance by attempt number. Queue pages advance by queue name. Job summaries omit payload and result, and attempt views omit lease tokens. Worker liveness uses the database clock and `WORKER_STALE_AFTER`.

Run `go test -count=1 -tags=integration ./internal/api -run TestHTTPLists` to exercise filters, ordering, page boundaries, and invalid cursors.

## Running through a worker

The [Go](../examples/submit.go), [TypeScript](../examples/submit.ts), and [Python](../examples/submit.py) producers submit the same report with caller-supplied keys. [generateReport](../cmd/worker/report.go) validates the payload and returns a deterministic count and sum. The worker's fenced completion stores that JSON, which the detail endpoint returns. Follow the [HTTP setup](../README.md#local-http-api) and run `go run ./examples local-report-go` with a local worker running.
