package worker

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"taskforge/internal/queue"
)

func TestLeaseLossCancelsHandlerWithoutFinalizing(t *testing.T) {
	options := defaultTestOptions()
	options.LeaseTTL, options.RenewInterval, options.QueryTimeout = 2*time.Second, 40*time.Millisecond, 10*time.Millisecond
	store := testStore{
		renew: func(context.Context) (bool, error) { return false, queue.ErrLostLease },
		finish: func(context.Context, queue.Completion) (queue.Job, error) {
			t.Fatal("worker attempted to finalize after losing its lease")
			return queue.Job{}, nil
		},
	}
	w := makeWorker(t, options, store, func(ctx context.Context, _ queue.Job) (json.RawMessage, error) {
		<-ctx.Done()
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Errorf("handler context ended with %v", ctx.Err())
		}
		return nil, ctx.Err()
	})
	if !w.execute(t.Context(), fakeJob("lost"), time.Now().Add(options.LeaseTTL), time.Now()) {
		t.Fatal("worker treated lost ownership as a database failure")
	}
}

func TestRenewalRetriesAndSignalsCancellation(t *testing.T) {
	options := defaultTestOptions()
	options.LeaseTTL, options.RenewInterval, options.QueryTimeout = 2*time.Second, 40*time.Millisecond, 10*time.Millisecond
	calls := 0
	finished := false
	store := testStore{
		renew: func(context.Context) (bool, error) {
			calls++
			if calls == 1 {
				return false, errors.New("temporary database outage")
			}
			return true, nil
		},
		finish: func(_ context.Context, output queue.Completion) (queue.Job, error) {
			finished = true
			if output.ErrorSummary != "handler cancelled" {
				t.Fatalf("cancellation finalization had summary %q", output.ErrorSummary)
			}
			return queue.Job{Status: queue.Cancelled}, nil
		},
	}
	w := makeWorker(t, options, store, func(ctx context.Context, _ queue.Job) (json.RawMessage, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	w.execute(t.Context(), fakeJob("cancelled"), time.Now().Add(options.LeaseTTL), time.Now())
	if calls < 2 || !finished {
		t.Fatalf("renewal attempts=%d, finalized=%t", calls, finished)
	}
}
