package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"taskforge/internal/queue"
	"taskforge/internal/retry"
)

// ErrShutdownDeadline indicates that a handler exceeded the process cleanup window.
var ErrShutdownDeadline = errors.New("worker shutdown cleanup deadline elapsed")

var errHandlerPanic = errors.New("handler panicked")

const maxPollBackoff = 5 * time.Second

// Store is the persistence boundary for the execution loop.
type Store interface {
	Claim(ctx context.Context, queues []string, workerID string, ttl time.Duration) (queue.Job, bool, error)
	Renew(ctx context.Context, id string, owner queue.Owner, ttl time.Duration) (bool, error)
	Finish(ctx context.Context, id string, owner queue.Owner, output queue.Completion) (queue.Job, error)
	Recover(ctx context.Context, limit int, policy retry.Policy) (int, error)
	Heartbeat(ctx context.Context, id string, queues []string, concurrency int) error
}

// Observer records worker execution and storage outcomes.
type Observer interface {
	AttemptStarted(wait time.Duration)
	AttemptStopped()
	HandlerDispatched(delay time.Duration)
	AttemptFinished(outcome queue.AttemptOutcome, elapsed time.Duration)
	DatabaseError()
	LeaseLost()
	Recovered(count int)
}

// Options configures worker identity, concurrency, and local deadlines.
type Options struct {
	ID                string
	Queues            []string
	Concurrency       int
	LeaseTTL          time.Duration
	RenewInterval     time.Duration
	RecoveryInterval  time.Duration
	HeartbeatInterval time.Duration
	QueryTimeout      time.Duration
	PollInterval      time.Duration
	DrainGrace        time.Duration
	CleanupTimeout    time.Duration
	RetryPolicy       retry.Policy
	Observer          Observer
}

// Worker runs one claim and execution loop per configured slot.
type Worker struct {
	options  Options
	store    Store
	handlers map[string]Handler
	logger   *slog.Logger
	ready    atomic.Bool
}

// New constructs a worker with an immutable handler registry and queue selection.
func New(options Options, store Store, registry Registry, logger *slog.Logger) (*Worker, error) {
	switch {
	case store == nil || logger == nil:
		return nil, errors.New("worker store and logger are required")
	case options.ID == "":
		return nil, errors.New("worker ID is required")
	case len(registry.handlers) == 0:
		return nil, errors.New("at least one job handler is required")
	case options.Concurrency < 1 || options.Concurrency > queue.MaxWorkerConcurrency:
		return nil, fmt.Errorf("worker concurrency must be between 1 and %d", queue.MaxWorkerConcurrency)
	case options.LeaseTTL <= 0 || options.LeaseTTL > time.Hour:
		return nil, errors.New("worker lease TTL must be positive and at most one hour")
	case options.RenewInterval < 10*time.Millisecond || options.RenewInterval >= options.LeaseTTL/2:
		return nil, errors.New("worker renewal interval must be at least 10 milliseconds and below half the lease TTL")
	case options.QueryTimeout <= 0 || options.QueryTimeout >= options.RenewInterval:
		return nil, errors.New("database query timeout must be positive and shorter than the renewal interval")
	case options.RecoveryInterval < 10*time.Millisecond || options.RecoveryInterval > time.Minute:
		return nil, errors.New("recovery interval must be between 10 milliseconds and one minute")
	case options.HeartbeatInterval < 10*time.Millisecond || options.HeartbeatInterval > time.Minute:
		return nil, errors.New("worker heartbeat interval must be between 10 milliseconds and one minute")
	case options.PollInterval < 10*time.Millisecond || options.PollInterval > maxPollBackoff:
		return nil, errors.New("worker poll interval must be between 10 milliseconds and five seconds")
	case options.DrainGrace <= 0 || options.DrainGrace > time.Hour:
		return nil, errors.New("worker drain grace must be positive and at most one hour")
	case options.CleanupTimeout <= 0 || options.CleanupTimeout > time.Minute:
		return nil, errors.New("worker cleanup timeout must be positive and at most one minute")
	}
	if err := queue.ValidateWorkerQueues(options.Queues); err != nil {
		return nil, err
	}
	if err := options.RetryPolicy.Validate(); err != nil {
		return nil, err
	}
	options.Queues = slices.Clone(options.Queues)
	return &Worker{
		options:  options,
		store:    store,
		handlers: maps.Clone(registry.handlers),
		logger:   logger.With("worker_id", options.ID),
	}, nil
}

// Run starts the slots. Cancellation stops claims, drains handlers, and bounds cleanup.
// The command should exit if Run returns ErrShutdownDeadline.
func (w *Worker) Run(ctx context.Context) error {
	if ctx.Err() != nil {
		return nil
	}
	if err := w.heartbeat(ctx); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return errors.New("register worker liveness: check PostgreSQL availability and migrations")
	}
	w.logger.Info("worker started", "concurrency", w.options.Concurrency, "queues", w.options.Queues)
	w.ready.Store(true)

	active, cancelActive := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelActive()

	var slots sync.WaitGroup
	slots.Go(func() { w.sweepLeases(ctx) })
	slots.Go(func() { w.reportLiveness(ctx) })
	for range w.options.Concurrency {
		slots.Go(func() {
			w.runSlot(ctx, active)
		})
	}
	done := make(chan struct{})
	go func() {
		slots.Wait()
		close(done)
	}()

	<-ctx.Done()
	w.ready.Store(false)
	w.logger.Info("worker draining")
	grace := time.NewTimer(w.options.DrainGrace)
	defer grace.Stop()
	select {
	case <-done:
		return nil
	case <-grace.C:
		cancelActive()
	}

	cleanup := time.NewTimer(w.options.CleanupTimeout)
	defer cleanup.Stop()
	select {
	case <-done:
		return nil
	case <-cleanup.C:
		return ErrShutdownDeadline
	}
}

// Ready reports whether the worker has registered and is accepting jobs.
func (w *Worker) Ready() bool {
	return w.ready.Load()
}

func (w *Worker) heartbeat(ctx context.Context) error {
	return w.store.Heartbeat(ctx, w.options.ID, w.options.Queues, w.options.Concurrency)
}

func (w *Worker) reportLiveness(ctx context.Context) {
	for waitFor(ctx, w.options.HeartbeatInterval) {
		if err := w.heartbeat(ctx); err != nil && ctx.Err() == nil {
			w.recordDatabaseError()
			w.logger.Warn("worker heartbeat failed")
		}
	}
}

func (w *Worker) runSlot(claimCtx, activeCtx context.Context) {
	backoff := w.options.PollInterval
	for claimCtx.Err() == nil {
		claimStarted := time.Now()
		job, claimed, err := w.store.Claim(claimCtx, w.options.Queues, w.options.ID, w.options.LeaseTTL)
		claimReturned := time.Now()
		switch {
		case err != nil:
			if claimCtx.Err() != nil {
				return
			}
			w.logger.Warn("claim failed")
			w.recordDatabaseError()
			if !waitForPoll(claimCtx, backoff) {
				return
			}
			backoff = min(2*backoff, maxPollBackoff)
		case !claimed:
			backoff = w.options.PollInterval
			if !waitForPoll(claimCtx, backoff) {
				return
			}
		default:
			if w.execute(activeCtx, job, claimStarted.Add(w.options.LeaseTTL), claimReturned) {
				backoff = w.options.PollInterval
			} else {
				if !waitForPoll(claimCtx, backoff) {
					return
				}
				backoff = min(2*backoff, maxPollBackoff)
			}
		}
	}
}

func (w *Worker) execute(activeCtx context.Context, job queue.Job, leaseDeadline, claimReturned time.Time) bool {
	log := w.logger.With("job_id", job.ID, "queue", job.Queue, "type", job.Type, "attempt", job.Attempts)
	if job.Lease == nil {
		log.Error("claim returned without a lease")
		return false
	}
	started := time.Now()
	if w.options.Observer != nil {
		w.options.Observer.AttemptStarted(max(0, job.UpdatedAt.Sub(job.RunAt)))
		defer w.options.Observer.AttemptStopped()
	}
	log.Info("job claimed")
	handlerCtx, cancelHandler := context.WithTimeout(activeCtx, time.Duration(job.TimeoutSeconds)*time.Second)
	var safeUntil atomic.Pointer[time.Time]
	safeUntil.Store(&leaseDeadline)
	var finalizing atomic.Bool
	renewCtx, stopRenew := context.WithCancel(context.WithoutCancel(activeCtx))
	renewalDone := make(chan struct{})
	go func() {
		defer close(renewalDone)
		w.keepLease(renewCtx, job, &safeUntil, &finalizing, cancelHandler, log)
	}()
	defer func() {
		stopRenew()
		<-renewalDone
	}()
	if w.options.Observer != nil {
		w.options.Observer.HandlerDispatched(time.Since(claimReturned))
	}
	output := w.runHandler(handlerCtx, job)
	cancelHandler()

	// The handler's deadline must not cancel its database cleanup.
	finalizing.Store(true)
	leaseLimit := safeUntil.Load()
	if leaseLimit == nil {
		w.recordLeaseLoss()
		return true
	}
	if !time.Now().Before(*leaseLimit) {
		log.Warn("job lease no longer confirmed")
		w.recordLeaseLoss()
		return true
	}
	finishDeadline := minTime(time.Now().Add(w.options.CleanupTimeout), *leaseLimit)
	finishCtx, cancelFinish := context.WithDeadline(context.WithoutCancel(activeCtx), finishDeadline)
	defer cancelFinish()
	finished, err := w.store.Finish(finishCtx, job.ID, job.Lease.Owner, output)
	if errors.Is(err, queue.ErrInvalid) && output.ErrorSummary == "" {
		finished, err = w.store.Finish(finishCtx, job.ID, job.Lease.Owner, queue.Completion{
			ErrorSummary: "handler returned an invalid result",
		})
	}
	switch {
	case errors.Is(err, queue.ErrLostLease):
		log.Warn("job lease lost")
		w.recordLeaseLoss()
	case err != nil:
		log.Error("job finalization failed")
		w.recordDatabaseError()
		return false
	default:
		duration := time.Since(started)
		log.Info("job finished", "status", finished.Status, "duration", duration)
		if w.options.Observer != nil {
			outcome := queue.AttemptOutcome(finished.Status)
			if finished.Status == queue.Pending {
				outcome = queue.AttemptRetry
			}
			w.options.Observer.AttemptFinished(outcome, duration)
		}
	}
	return true
}

func (w *Worker) recordDatabaseError() {
	if w.options.Observer != nil {
		w.options.Observer.DatabaseError()
	}
}

func (w *Worker) recordLeaseLoss() {
	if w.options.Observer != nil {
		w.options.Observer.LeaseLost()
	}
}

func (w *Worker) runHandler(ctx context.Context, job queue.Job) queue.Completion {
	handler := w.handlers[job.Type]
	if handler == nil {
		return queue.Completion{ErrorSummary: "job type has no registered handler"}
	}
	var output json.RawMessage
	var err error
	var permanent *permanentError
	if ctx.Err() == nil {
		output, err = invokeHandler(ctx, job, handler)
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return w.retryFailure(job, "handler deadline exceeded")
	case errors.Is(ctx.Err(), context.Canceled):
		return w.retryFailure(job, "handler cancelled")
	case errors.Is(err, errHandlerPanic):
		return w.retryFailure(job, "handler panicked")
	case errors.As(err, &permanent):
		return queue.Completion{ErrorSummary: "handler permanently rejected the job"}
	case err != nil:
		return w.retryFailure(job, "handler failed")
	default:
		return queue.Completion{Result: output}
	}
}

func (w *Worker) retryFailure(job queue.Job, summary string) queue.Completion {
	output := queue.Completion{ErrorSummary: summary}
	if job.Attempts < job.MaxAttempts {
		output.RetryDelay = w.options.RetryPolicy.Delay(job.Attempts, rand.N[time.Duration])
	}
	return output
}

func invokeHandler(ctx context.Context, job queue.Job, handler Handler) (_ json.RawMessage, err error) {
	defer func() {
		if recover() != nil {
			err = errHandlerPanic
		}
	}()
	return handler(ctx, job)
}

func waitForPoll(ctx context.Context, period time.Duration) bool {
	half := period / 2
	return waitFor(ctx, half+rand.N(period-half+1))
}

func waitFor(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
