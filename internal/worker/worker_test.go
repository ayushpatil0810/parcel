package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"taskforge/internal/queue"
	"taskforge/internal/retry"
)

func TestRegistryRejectsDuplicateHandlers(t *testing.T) {
	var registry Registry
	handler := func(context.Context, queue.Job) (json.RawMessage, error) { return nil, nil }
	if err := registry.Register("noop", handler); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("noop", handler); err == nil {
		t.Fatal("duplicate handler registration succeeded")
	}
}

func TestRunReportsLivenessBeforePolling(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var count atomic.Int32
	heartbeats := make(chan int32, 2)
	store := testStore{
		claim: func(context.Context) (queue.Job, bool, error) {
			if count.Load() == 0 {
				t.Error("worker polled before initial heartbeat")
			}
			return queue.Job{}, false, nil
		},
		beat: func(ctx context.Context) error {
			select {
			case heartbeats <- count.Add(1):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}
	opts := defaultTestOptions()
	opts.HeartbeatInterval = 10 * time.Millisecond
	w := makeWorker(t, opts, store, func(context.Context, queue.Job) (json.RawMessage, error) { return nil, nil })
	done := startWorker(ctx, w)
	if first, second := receive(t, heartbeats), receive(t, heartbeats); first != 1 || second != 2 {
		t.Fatalf("heartbeat order = %d, %d", first, second)
	}
	cancel()
	if err := receive(t, done); err != nil {
		t.Fatal(err)
	}
}

func TestRunLimitsClaimsAndDrainsActiveJobs(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls atomic.Int32
	entered := make(chan context.Context, 2)
	finished := make(chan queue.Completion, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseHandlers := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseHandlers()

	store := testStore{
		claim: func(context.Context) (queue.Job, bool, error) {
			number := calls.Add(1)
			return fakeJob(fmt.Sprint(number)), true, nil
		},
		finish: func(_ context.Context, output queue.Completion) (queue.Job, error) {
			finished <- output
			return queue.Job{Status: queue.Succeeded}, nil
		},
	}
	options := defaultTestOptions()
	options.Concurrency = 2
	w := makeWorker(t, options, store, func(ctx context.Context, _ queue.Job) (json.RawMessage, error) {
		select {
		case entered <- ctx:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case <-release:
			return []byte(`{"ok":true}`), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	done := startWorker(ctx, w)
	first, second := receive(t, entered), receive(t, entered)
	if !w.Ready() {
		t.Fatal("active worker did not report readiness")
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("worker made %d claims for two occupied slots", got)
	}

	cancel()
	if first.Err() != nil || second.Err() != nil {
		t.Fatal("stopping claims immediately cancelled an active handler")
	}
	releaseHandlers()
	for range 2 {
		output := receive(t, finished)
		if output.ErrorSummary != "" || len(output.Result) == 0 {
			t.Fatalf("draining discarded handler output: %+v", output)
		}
	}
	if err := receive(t, done); err != nil {
		t.Fatal(err)
	}
	if w.Ready() {
		t.Fatal("drained worker still reported readiness")
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("worker made another claim during drain: %d total", got)
	}
}

func TestHandlerDeadlineOverridesLateSuccess(t *testing.T) {
	store := testStore{
		finish: func(ctx context.Context, output queue.Completion) (queue.Job, error) {
			if ctx.Err() != nil || output.ErrorSummary != "handler deadline exceeded" || output.Result != nil {
				t.Fatalf("timeout cleanup received %+v under context error %v", output, ctx.Err())
			}
			return queue.Job{Status: queue.DeadLetter}, nil
		},
	}
	w := makeWorker(t, defaultTestOptions(), store, func(ctx context.Context, _ queue.Job) (json.RawMessage, error) {
		<-ctx.Done()
		return []byte(`{"late":true}`), nil
	})
	job := fakeJob("timeout")
	job.TimeoutSeconds = 1
	w.execute(t.Context(), job, time.Now().Add(5*time.Second), time.Now())
}

func TestHandlerFailuresAreRedacted(t *testing.T) {
	for _, tt := range []struct {
		name    string
		handler Handler
		summary string
		retries bool
	}{
		{"error", func(context.Context, queue.Job) (json.RawMessage, error) {
			return nil, errors.New("sensitive upstream details")
		}, "handler failed", true},
		{"panic", func(context.Context, queue.Job) (json.RawMessage, error) {
			panic("sensitive panic details")
		}, "handler panicked", true},
		{"permanent error", func(context.Context, queue.Job) (json.RawMessage, error) {
			return nil, Permanent(errors.New("sensitive upstream details"))
		}, "handler permanently rejected the job", false},
		{"invalid result", func(context.Context, queue.Job) (json.RawMessage, error) {
			return []byte(`{`), nil
		}, "handler returned an invalid result", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var recorded queue.Completion
			store := testStore{
				finish: func(_ context.Context, output queue.Completion) (queue.Job, error) {
					if _, err := output.Normalize(); err != nil {
						return queue.Job{}, err
					}
					recorded = output
					return queue.Job{Status: queue.DeadLetter}, nil
				},
			}
			w := makeWorker(t, defaultTestOptions(), store, tt.handler)
			w.execute(t.Context(), fakeJob("error"), time.Now().Add(5*time.Second), time.Now())
			if recorded.ErrorSummary != tt.summary || recorded.Result != nil || (recorded.RetryDelay > 0) != tt.retries {
				t.Fatalf("recorded %+v, want safe summary %q", recorded, tt.summary)
			}
		})
	}
}

func TestRunBoundsShutdownForUncooperativeHandler(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	releaseHandler := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseHandler()

	store := testStore{
		claim: func(context.Context) (queue.Job, bool, error) {
			return fakeJob("slow"), true, nil
		},
		finish: func(_ context.Context, output queue.Completion) (queue.Job, error) {
			if output.ErrorSummary != "handler cancelled" {
				t.Errorf("unexpected completion: %+v", output)
			}
			close(finished)
			return queue.Job{Status: queue.DeadLetter}, nil
		},
	}
	options := defaultTestOptions()
	options.DrainGrace = 10 * time.Millisecond
	options.CleanupTimeout = 20 * time.Millisecond
	w := makeWorker(t, options, store, func(context.Context, queue.Job) (json.RawMessage, error) {
		close(entered)
		<-release
		return nil, nil
	})
	done := startWorker(ctx, w)
	receive(t, entered)
	cancel()
	if err := receive(t, done); !errors.Is(err, ErrShutdownDeadline) {
		t.Fatalf("Run returned %v, want the hard shutdown deadline", err)
	}
	releaseHandler()
	receive(t, finished)
}

type testStore struct {
	claim  func(context.Context) (queue.Job, bool, error)
	renew  func(context.Context) (bool, error)
	beat   func(context.Context) error
	finish func(context.Context, queue.Completion) (queue.Job, error)
}

func (s testStore) Claim(ctx context.Context, _ []string, _ string, _ time.Duration) (queue.Job, bool, error) {
	return s.claim(ctx)
}

func (s testStore) Finish(ctx context.Context, _ string, _ queue.Owner, output queue.Completion) (queue.Job, error) {
	return s.finish(ctx, output)
}

func (s testStore) Renew(ctx context.Context, _ string, _ queue.Owner, _ time.Duration) (bool, error) {
	if s.renew == nil {
		return false, nil
	}
	return s.renew(ctx)
}

func (s testStore) Recover(context.Context, int, retry.Policy) (int, error) {
	return 0, nil
}

func (s testStore) Heartbeat(ctx context.Context, _ string, _ []string, _ int) error {
	if s.beat == nil {
		return nil
	}
	return s.beat(ctx)
}

func defaultTestOptions() Options {
	return Options{
		ID: "test-worker", Queues: []string{"default"}, Concurrency: 1,
		LeaseTTL: 10 * time.Second, RenewInterval: 3 * time.Second,
		RecoveryInterval:  5 * time.Second,
		HeartbeatInterval: 10 * time.Second,
		QueryTimeout:      100 * time.Millisecond, PollInterval: 20 * time.Millisecond,
		DrainGrace: time.Second, CleanupTimeout: time.Second,
		RetryPolicy: retry.Policy{Base: time.Second, Cap: 5 * time.Minute},
	}
}

func fakeJob(id string) queue.Job {
	return queue.Job{
		ID: id, Queue: "default", Type: "noop", Status: queue.Running, Attempts: 1, MaxAttempts: 3,
		TimeoutSeconds: 5, Lease: &queue.Lease{Owner: queue.Owner{WorkerID: "test-worker", Token: id}},
	}
}

func makeWorker(t *testing.T, options Options, store Store, handler Handler) *Worker {
	t.Helper()
	var registry Registry
	if err := registry.Register("noop", handler); err != nil {
		t.Fatal(err)
	}
	w, err := New(options, store, registry, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func startWorker(ctx context.Context, worker *Worker) <-chan error {
	done := make(chan error, 1)
	go func() {
		done <- worker.Run(ctx)
	}()
	return done
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case value := <-ch:
		return value
	case <-timer.C:
		t.Fatal("timed out waiting for worker")
		var zero T
		return zero
	}
}
