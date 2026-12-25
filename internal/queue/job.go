// Package queue defines the domain model for durable job execution.
package queue

import (
	"encoding/json"
	"errors"
	"time"
)

var (
	// ErrInvalid marks input that violates the queue contract.
	ErrInvalid = errors.New("invalid queue input")
	// ErrNotFound marks a missing job.
	ErrNotFound = errors.New("job not found")
	// ErrIdempotencyConflict marks reuse of a key with different input.
	ErrIdempotencyConflict = errors.New("idempotency key already used with different input")
	// ErrInvalidTransition marks an operation rejected by the job's current state.
	ErrInvalidTransition = errors.New("job state does not allow this operation")
	// ErrUnavailable marks temporary unavailability of the durable queue.
	ErrUnavailable = errors.New("queue storage is unavailable")
	// ErrLostLease marks an expired, changed, or missing attempt owner.
	ErrLostLease = errors.New("job lease lost")
)

// Status describes a job's durable lifecycle state.
type Status string

const (
	Pending    Status = "pending"
	Running    Status = "running"
	Succeeded  Status = "succeeded"
	DeadLetter Status = "dead_letter"
	Cancelled  Status = "cancelled"
)

// Valid reports whether s is a recognized job status.
func (s Status) Valid() bool {
	switch s {
	case Pending, Running, Succeeded, DeadLetter, Cancelled:
		return true
	default:
		return false
	}
}

// Owner identifies exactly one lease held by a worker process.
type Owner struct {
	WorkerID string
	Token    string
}

// Lease records a running attempt's owner and its database-clock expiry.
type Lease struct {
	Owner
	ExpiresAt time.Time
}

// Job describes a persisted task. A lease is present only while the job is running.
type Job struct {
	ID                string
	Queue             string
	Type              string
	Payload           json.RawMessage
	Status            Status
	Priority          int
	RunAt             time.Time
	Attempts          int
	MaxAttempts       int
	TimeoutSeconds    int
	Lease             *Lease
	CancelRequestedAt *time.Time
	Result            json.RawMessage
	LastError         *string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	CompletedAt       *time.Time
	ReplayOf          *string
}

// AttemptOutcome describes the history of an individual execution attempt.
type AttemptOutcome string

const (
	AttemptRunning      AttemptOutcome = "running"
	AttemptSucceeded    AttemptOutcome = "succeeded"
	AttemptRetry        AttemptOutcome = "retry"
	AttemptDeadLetter   AttemptOutcome = "dead_letter"
	AttemptCancelled    AttemptOutcome = "cancelled"
	AttemptLeaseExpired AttemptOutcome = "lease_expired"
)

// Attempt preserves the timestamps and outcome of one committed claim.
type Attempt struct {
	JobID      string
	Number     int
	Owner      Owner
	StartedAt  time.Time
	FinishedAt *time.Time
	Outcome    AttemptOutcome
	Error      *string
}
