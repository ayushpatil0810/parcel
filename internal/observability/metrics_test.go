package observability

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"

	"taskforge/internal/queue"
)

func TestMetricsExposeBoundedLabels(t *testing.T) {
	metrics := NewMetrics(2, true)
	metrics.Enqueued()
	metrics.Request("/api/v1/jobs/{id}", http.MethodGet, 200, time.Millisecond)
	metrics.AttemptStarted(2 * time.Millisecond)
	metrics.HandlerDispatched(5 * time.Microsecond)
	metrics.AttemptFinished(queue.AttemptSucceeded, time.Millisecond)
	metrics.Recovered(2)
	metrics.AttemptStopped()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	metrics.RefreshQueues(ctx, func(context.Context) (queue.Backlog, error) {
		cancel()
		return queue.Backlog{Counts: map[queue.Status]int64{queue.Pending: 3}, OldestDueAgeSeconds: 2}, nil
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	response := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), "GET", "/metrics", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("metrics returned %d: %s", response.Code, response.Body)
	}
	parser := expfmt.NewTextParser(model.LegacyValidation)
	families, err := parser.TextToMetricFamilies(strings.NewReader(response.Body.String()))
	if err != nil {
		t.Fatalf("Prometheus parser rejected scrape: %v", err)
	}
	for name, family := range families {
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				switch label.GetName() {
				case "outcome", "route", "method", "status_class", "status":
				default:
					t.Errorf("metric %s exposed unexpected label %q", name, label.GetName())
				}
			}
		}
	}
	for _, want := range []string{
		"taskforge_jobs_enqueued_total 1",
		`taskforge_job_attempts_total{outcome="succeeded"} 1`,
		`taskforge_job_attempts_total{outcome="lease_expired"} 2`,
		`taskforge_http_request_duration_seconds_count{method="GET",route="/api/v1/jobs/{id}",status_class="2xx"} 1`,
		"taskforge_worker_active_jobs 0",
		"taskforge_worker_capacity 2",
		"taskforge_job_dispatch_delay_seconds_count 1",
		`taskforge_queue_jobs{status="pending"} 3`,
	} {
		if !strings.Contains(response.Body.String(), want) {
			t.Errorf("metrics missing %q", want)
		}
	}
}
