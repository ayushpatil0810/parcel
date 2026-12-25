package worker

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"taskforge/internal/queue"
)

// keepLease retains a monotonic lower bound on the current lease deadline.
// A renewal statement cannot start before the request begins on this process.
func (w *Worker) keepLease(
	ctx context.Context,
	job queue.Job,
	safeUntil *atomic.Pointer[time.Time],
	finalizing *atomic.Bool,
	cancelHandler context.CancelFunc,
	log *slog.Logger,
) {
	delay := w.options.RenewInterval
	for {
		limit := *safeUntil.Load()
		if !waitFor(ctx, min(delay, time.Until(limit))) {
			return
		}
		started := time.Now()
		if !started.Before(limit) {
			break
		}

		queryCtx, cancel := context.WithDeadline(ctx, limit)
		cancelRequested, err := w.store.Renew(queryCtx, job.ID, job.Lease.Owner, w.options.LeaseTTL)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, queue.ErrLostLease) {
			break
		}
		if err != nil {
			w.recordDatabaseError()
			if delay == w.options.RenewInterval {
				log.Warn("job lease renewal failed")
			}
			delay = min(w.options.RenewInterval/4, 250*time.Millisecond)
			continue
		}

		nextLimit := started.Add(w.options.LeaseTTL)
		safeUntil.Store(&nextLimit)
		delay = w.options.RenewInterval
		if cancelRequested {
			cancelHandler()
		}
	}
	safeUntil.Store(nil)
	cancelHandler()
	if !finalizing.Load() {
		log.Warn("job lease lost")
	}
}

func (w *Worker) sweepLeases(ctx context.Context) {
	const batchSize = 64
	for ctx.Err() == nil {
		count, err := w.store.Recover(ctx, batchSize, w.options.RetryPolicy)
		switch {
		case err != nil && ctx.Err() == nil:
			w.logger.Warn("lease recovery failed")
			w.recordDatabaseError()
		case count > 0:
			w.logger.Info("expired jobs recovered", "count", count)
			if w.options.Observer != nil {
				w.options.Observer.Recovered(count)
			}
		}
		if !waitFor(ctx, w.options.RecoveryInterval) {
			return
		}
	}
}
