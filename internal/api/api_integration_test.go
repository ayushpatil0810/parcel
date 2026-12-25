//go:build integration

package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"taskforge/internal/queue"
	"taskforge/internal/storage/postgres"
	"taskforge/internal/testpostgres"
	"taskforge/migrations"
)

const localTestToken = "integration-token-fixture"

func TestHTTPSubmissionAndDetail(t *testing.T) {
	server, store := integrationAPI(t)
	const body = `{"type":"report","payload":{"report_id":"local"},"idempotency_key":"sample"}`
	created := request(t, server, "POST", "/api/v1/jobs", body, "application/json", localTestToken, 201)
	var original jobDetail
	if err := json.Unmarshal(created.Body.Bytes(), &original); err != nil || original.ID == "" ||
		original.Queue != "default" || original.Status != queue.Pending || original.Priority != 5 {
		t.Fatalf("unexpected submission: %+v, error=%v", original, err)
	}
	path := "/api/v1/jobs/" + original.ID
	if created.Header().Get("Location") != path {
		t.Fatalf("missing location: %v", created.Header())
	}
	duplicate := request(t, server, "POST", "/api/v1/jobs", body, "application/json", localTestToken, 200)
	var repeated jobDetail
	if err := json.Unmarshal(duplicate.Body.Bytes(), &repeated); err != nil || repeated.ID != original.ID {
		t.Fatalf("duplicate returned job %q, error=%v", repeated.ID, err)
	}
	request(t, server, "POST", "/api/v1/jobs", strings.Replace(body, "local", "different", 1),
		"application/json", localTestToken, 409)

	job, ok, err := store.Claim(t.Context(), []string{"default"}, "8e8203ef-01eb-46d5-b980-023a331e2178", time.Minute)
	if err != nil || !ok || job.Lease == nil || job.ID != original.ID {
		t.Fatalf("claim failed: claimed=%t, error=%v", ok, err)
	}
	inspected := request(t, server, "GET", path, "", "", localTestToken, 200)
	if strings.Contains(inspected.Body.String(), job.Lease.Token) || strings.Contains(inspected.Body.String(), "fingerprint") {
		t.Fatal("job detail exposed storage credentials")
	}
	var detail jobDetail
	if err := json.Unmarshal(inspected.Body.Bytes(), &detail); err != nil || detail.Status != queue.Running ||
		!strings.Contains(string(detail.Payload), "report_id") {
		t.Fatalf("unexpected inspected job: %+v, error=%v", detail, err)
	}
}

func TestHTTPInputAndAuthenticationBoundaries(t *testing.T) {
	server, _ := integrationAPI(t)
	for _, tt := range []struct {
		name, method, path, body, mediaType, token string
		status                                     int
	}{
		{"no authentication", "POST", "/api/v1/jobs", "", "", "", 401},
		{"wrong authentication", "POST", "/api/v1/jobs", "", "", "wrong", 401},
		{"content type", "POST", "/api/v1/jobs", "{}", "text/plain", localTestToken, 415},
		{"unknown field", "POST", "/api/v1/jobs", `{"type":"noop","payload":{},"extra":true}`, "application/json", localTestToken, 400},
		{"trailing JSON", "POST", "/api/v1/jobs", `{"type":"noop","payload":{}} {}`, "application/json", localTestToken, 400},
		{"oversized body", "POST", "/api/v1/jobs", strings.Repeat(" ", maxBodyBytes+1), "application/json", localTestToken, 413},
		{"bad payload", "POST", "/api/v1/jobs", `{"type":"noop","payload":[]}`, "application/json", localTestToken, 400},
		{"bad job ID", "GET", "/api/v1/jobs/wrong", "", "", localTestToken, 400},
		{"missing job", "GET", "/api/v1/jobs/00000000-0000-0000-0000-000000000000", "", "", localTestToken, 404},
		{"wrong method", "DELETE", "/api/v1/jobs", "", "", localTestToken, 405},
		{"missing route", "GET", "/api/v1/missing", "", "", localTestToken, 404},
	} {
		t.Run(tt.name, func(t *testing.T) {
			response := request(t, server, tt.method, tt.path, tt.body, tt.mediaType, tt.token, tt.status)
			var problem errorEnvelope
			if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil || problem.Error.Code == "" ||
				problem.Error.RequestID != response.Header().Get(requestIDHeader) {
				t.Fatalf("invalid error envelope: %s, error=%v", response.Body, err)
			}
			if tt.status == 405 && response.Header().Get("Allow") == "" {
				t.Fatal("method error did not send Allow")
			}
		})
	}
	request(t, server, "GET", "/healthz", "", "", "", 200)
	request(t, server, "GET", "/readyz", "", "", "", 200)
	server.options.Readiness = func(context.Context) error { return errors.New("database offline") }
	request(t, server, "GET", "/readyz", "", "", "", 503)
}

func integrationAPI(t *testing.T) (*Server, *postgres.Store) {
	t.Helper()
	pool := testpostgres.New(t)
	store := postgres.New(pool, 3*time.Second)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server, err := New(store, Options{
		Token: localTestToken, RequestTimeout: 5 * time.Second,
		Readiness: func(ctx context.Context) error { return store.CheckSchema(ctx, migrations.SchemaVersion) },
	}, logger)
	if err != nil {
		t.Fatal(err)
	}
	return server, store
}

func request(t *testing.T, server http.Handler, method, path, body, mediaType, token string, want int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if mediaType != "" {
		req.Header.Set("Content-Type", mediaType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	server.ServeHTTP(response, req)
	if response.Code != want || response.Header().Get(requestIDHeader) == "" {
		t.Fatalf("%s %s gave status=%d, request ID=%q, body=%s", method, path, response.Code,
			response.Header().Get(requestIDHeader), response.Body)
	}
	return response
}
