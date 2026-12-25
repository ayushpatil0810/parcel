package observability

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"taskforge/internal/queue"
)

// Metrics owns one process-local Prometheus registry.
type Metrics struct {
	registry      *prometheus.Registry
	enqueued      prometheus.Counter
	attempts      *prometheus.CounterVec
	recovered     prometheus.Counter
	leaseLost     prometheus.Counter
	databaseError prometheus.Counter
	execution     prometheus.Histogram
	queueWait     prometheus.Histogram
	dispatchDelay prometheus.Histogram
	requests      *prometheus.HistogramVec
	active        prometheus.Gauge
	queueCounts   *prometheus.GaugeVec
	oldestDue     prometheus.Gauge
	refreshed     prometheus.Gauge
	refreshErrors prometheus.Counter
}

// NewMetrics builds the fixed metrics used by the API and worker. A nonzero
// capacity registers worker gauges. Only a designated API process enables database aggregates.
func NewMetrics(capacity int, collectBacklog bool) *Metrics {
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	counter := func(name, help string) prometheus.Counter {
		value := prometheus.NewCounter(prometheus.CounterOpts{Namespace: "taskforge", Name: name, Help: help})
		registry.MustRegister(value)
		return value
	}
	gauge := func(name, help string) prometheus.Gauge {
		value := prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "taskforge", Name: name, Help: help})
		registry.MustRegister(value)
		return value
	}
	histogram := func(name, help string) prometheus.Histogram {
		value := prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: "taskforge", Name: name, Help: help,
			Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 5, 15, 60},
		})
		registry.MustRegister(value)
		return value
	}
	m := &Metrics{
		registry:      registry,
		enqueued:      counter("jobs_enqueued_total", "New API submissions and replays committed"),
		recovered:     counter("jobs_recovered_total", "Expired job leases recovered"),
		leaseLost:     counter("lease_lost_total", "Execution slots that lost confirmed ownership"),
		databaseError: counter("db_errors_total", "Database operation failures observed by a service"),
		execution:     histogram("job_execution_duration_seconds", "Job attempt execution and finalization time"),
		queueWait:     histogram("job_queue_wait_seconds", "Time between becoming due and being claimed"),
		attempts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "taskforge", Name: "job_attempts_total", Help: "Finalized job attempts by outcome",
		}, []string{"outcome"}),
		requests: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "taskforge", Name: "http_request_duration_seconds", Help: "API request time by route, method, and status class",
			Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 15},
		}, []string{"route", "method", "status_class"}),
	}
	registry.MustRegister(m.attempts, m.requests)
	if capacity > 0 {
		m.active = gauge("worker_active_jobs", "Job attempts occupying this worker's slots")
		gauge("worker_capacity", "Configured slots for this worker").Set(float64(capacity))
		m.dispatchDelay = prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: "taskforge", Name: "job_dispatch_delay_seconds",
			Help:    "Time from returned claim to dispatch of its handler",
			Buckets: []float64{0.000001, 0.000005, 0.00001, 0.00005, 0.0001, 0.001, 0.005, 0.025, 0.1},
		})
		registry.MustRegister(m.dispatchDelay)
	}
	if collectBacklog {
		m.queueCounts = prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "taskforge", Name: "queue_jobs", Help: "Jobs by state at the last database refresh",
		}, []string{"status"})
		registry.MustRegister(m.queueCounts)
		m.oldestDue = gauge("oldest_due_job_age_seconds", "Age of the oldest eligible job at the last refresh")
		m.refreshed = gauge("queue_refresh_timestamp_seconds", "Unix timestamp of the last successful queue refresh")
		m.refreshErrors = counter("queue_refresh_errors_total", "Failed queue aggregate refresh operations")
	}
	return m
}

// Handler exposes the local registry on the private operations listener.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{MaxRequestsInFlight: 2, Timeout: 3 * time.Second})
}

// Request records an HTTP request using a server route template and bounded method name.
func (m *Metrics) Request(route, method string, status int, elapsed time.Duration) {
	m.requests.WithLabelValues(route, method, strconv.Itoa(status/100)+"xx").Observe(elapsed.Seconds())
}

// Enqueued records a new API submission or replay.
func (m *Metrics) Enqueued() { m.enqueued.Inc() }

// DatabaseError records a failed database operation.
func (m *Metrics) DatabaseError() { m.databaseError.Inc() }

// AttemptStarted records queue wait and occupies a worker slot.
func (m *Metrics) AttemptStarted(wait time.Duration) {
	m.active.Inc()
	m.queueWait.Observe(wait.Seconds())
}

// AttemptStopped releases the active slot gauge.
func (m *Metrics) AttemptStopped() { m.active.Dec() }

// HandlerDispatched records the delay between returned claim and local handler dispatch.
func (m *Metrics) HandlerDispatched(delay time.Duration) { m.dispatchDelay.Observe(delay.Seconds()) }

// AttemptFinished records a committed handler outcome.
func (m *Metrics) AttemptFinished(outcome queue.AttemptOutcome, elapsed time.Duration) {
	m.attempts.WithLabelValues(string(outcome)).Inc()
	m.execution.Observe(elapsed.Seconds())
}

// LeaseLost records loss of confirmed ownership.
func (m *Metrics) LeaseLost() { m.leaseLost.Inc() }

// Recovered records committed recovery transitions.
func (m *Metrics) Recovered(count int) {
	m.recovered.Add(float64(count))
	m.attempts.WithLabelValues(string(queue.AttemptLeaseExpired)).Add(float64(count))
}

// RefreshQueues refreshes cached database aggregates independently of scrape traffic.
func (m *Metrics) RefreshQueues(ctx context.Context, fetch func(context.Context) (queue.Backlog, error), logger *slog.Logger) {
	if m.queueCounts == nil {
		return
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		backlog, err := fetch(ctx)
		if err != nil {
			if ctx.Err() == nil {
				m.refreshErrors.Inc()
				logger.Warn("queue metrics refresh failed")
			}
		} else {
			for _, status := range []queue.Status{queue.Pending, queue.Running, queue.Succeeded, queue.DeadLetter, queue.Cancelled} {
				m.queueCounts.WithLabelValues(string(status)).Set(float64(backlog.Counts[status]))
			}
			m.oldestDue.Set(backlog.OldestDueAgeSeconds)
			m.refreshed.SetToCurrentTime()
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}
