package api

import (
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
