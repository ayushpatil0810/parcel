package api

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"taskforge/internal/queue"
)

func TestHTTPLogsUseRouteTemplatesAndRedactInputs(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	const token = "auth-token-log-probe"
	server, err := New(deadlineStore{}, Options{
		Token: token, RequestTimeout: 20 * time.Millisecond, Readiness: func(context.Context) error { return nil },
	}, logger)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/jobs?probe=query-probe",
		strings.NewReader(`{"type":"noop","payload":{"message":"payload-log-probe"},"idempotency_key":"key-log-probe"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, req)
	text := logs.String()
	for _, forbidden := range []string{token, "query-probe", "payload-log-probe", "key-log-probe"} {
		if strings.Contains(text, forbidden) {
			t.Fatal("request log exposed caller input")
		}
	}
	if !strings.Contains(text, `"route":"/api/v1/jobs"`) || !strings.Contains(text, response.Header().Get(requestIDHeader)) {
		t.Fatalf("request log lacks route or correlation ID: %s", text)
	}
}

type deadlineStore struct{ Store }

func (deadlineStore) Enqueue(ctx context.Context, _ queue.Submission) (queue.Job, bool, error) {
	<-ctx.Done()
	return queue.Job{}, false, ctx.Err()
}

func TestHTTPDeadlineAndUnknownLengthBodyLimit(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server, err := New(deadlineStore{}, Options{
		Insecure: true, RequestTimeout: 20 * time.Millisecond, Readiness: func(context.Context) error { return nil },
	}, logger)
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		body string
		want int
	}{
		{`{"type":"noop","payload":{}}`, http.StatusServiceUnavailable},
		{strings.Repeat(" ", maxBodyBytes+1), http.StatusRequestEntityTooLarge},
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/jobs", strings.NewReader(tt.body))
		req.Header.Set("Content-Type", "application/json")
		req.ContentLength = -1
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		if response.Code != tt.want {
			t.Fatalf("status=%d, want %d, body=%s", response.Code, tt.want, response.Body)
		}
	}
}
