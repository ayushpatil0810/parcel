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
