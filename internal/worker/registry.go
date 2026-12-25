// Package worker executes registered Go handlers using bounded worker slots.
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"taskforge/internal/queue"
)

// Handler executes a job and should stop promptly when its context is cancelled.
type Handler func(ctx context.Context, job queue.Job) (json.RawMessage, error)

type permanentError struct{ cause error }

func (err *permanentError) Error() string { return err.cause.Error() }
func (err *permanentError) Unwrap() error { return err.cause }

// Permanent marks a handler error as ineligible for retry.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{cause: err}
}

// Registry collects handlers before the worker starts. A worker snapshots it at construction.
type Registry struct {
	handlers map[string]Handler
}

// Register adds a handler and rejects duplicate types.
func (r *Registry) Register(name string, handler Handler) error {
	switch {
	case !queue.ValidName(name):
		return errors.New("handler type must be a valid job type")
	case handler == nil:
		return errors.New("handler must be present")
	case r.handlers[name] != nil:
		return fmt.Errorf("handler already registered for %q", name)
	}
	if r.handlers == nil {
		r.handlers = make(map[string]Handler)
	}
	r.handlers[name] = handler
	return nil
}
