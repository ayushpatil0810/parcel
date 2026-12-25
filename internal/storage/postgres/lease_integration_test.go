//go:build integration

package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"taskforge/internal/queue"
	"taskforge/internal/testpostgres"
)

func TestRenewFencesOwnersAndObservesCancellation(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	job := enqueueAndClaim(t, ctx, store)
	stale := job.Lease.Owner
	stale.Token = "2e0c7469-660b-40bc-a3c4-cc8685a602b0"
	if _, err := store.Renew(ctx, job.ID, stale, time.Minute); !errors.Is(err, queue.ErrLostLease) {
		t.Fatalf("stale owner renewal returned %v", err)
	}
	if requested, err := store.Renew(ctx, job.ID, job.Lease.Owner, 2*time.Minute); err != nil || requested {
		t.Fatalf("live renewal requested=%t, error=%v", requested, err)
	}
	renewed, err := store.Get(ctx, job.ID)
	if err != nil || renewed.Lease == nil || renewed.Lease.Owner != job.Lease.Owner ||
		!renewed.Lease.ExpiresAt.After(job.Lease.ExpiresAt) ||
		renewed.Lease.ExpiresAt.Sub(renewed.UpdatedAt) != 2*time.Minute {
		t.Fatalf("invalid renewed lease: %+v, error=%v", renewed.Lease, err)
	}

	if _, err := pool.Exec(ctx, `UPDATE taskforge.jobs SET cancel_requested_at = statement_timestamp()
		WHERE id = $1::text::uuid`, job.ID); err != nil {
		t.Fatal(err)
	}
	if requested, err := store.Renew(ctx, job.ID, job.Lease.Owner, 2*time.Minute); err != nil || !requested {
		t.Fatalf("renewal with cancellation requested=%t, error=%v", requested, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE taskforge.jobs SET lease_expires_at = statement_timestamp()
		WHERE id = $1::text::uuid`, job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Renew(ctx, job.ID, job.Lease.Owner, 2*time.Minute); !errors.Is(err, queue.ErrLostLease) {
		t.Fatalf("expired owner renewal returned %v", err)
	}
}
