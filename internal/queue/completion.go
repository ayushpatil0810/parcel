package queue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"taskforge/internal/retry"
)

const (
	MaxResultBytes = 128 << 10
	MaxErrorBytes  = 2 << 10
)

// Completion supplies a result or a safe failure summary with an optional retry delay.
type Completion struct {
	Result       json.RawMessage
	ErrorSummary string
	RetryDelay   time.Duration
}

// Normalize validates the completion and bounds the data persisted in the queue.
func (c Completion) Normalize() (Completion, error) {
	switch {
	case c.ErrorSummary != "" && c.Result != nil:
		return Completion{}, fmt.Errorf("%w: a failed attempt cannot return a result", ErrInvalid)
	case c.RetryDelay != 0 && (c.ErrorSummary == "" || c.RetryDelay < time.Microsecond || c.RetryDelay > retry.MaxDelay):
		return Completion{}, fmt.Errorf("%w: retry requires a failure and a bounded delay", ErrInvalid)
	case len(c.ErrorSummary) > MaxErrorBytes || !utf8.ValidString(c.ErrorSummary) || strings.ContainsRune(c.ErrorSummary, 0):
		return Completion{}, fmt.Errorf("%w: invalid failure summary", ErrInvalid)
	case c.Result == nil:
		return c, nil
	case len(c.Result) > 2*MaxResultBytes || !utf8.Valid(c.Result):
		return Completion{}, fmt.Errorf("%w: invalid or oversized result", ErrInvalid)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, c.Result); err != nil {
		return Completion{}, fmt.Errorf("%w: result must be valid JSON", ErrInvalid)
	}
	if compact.Len() > MaxResultBytes {
		return Completion{}, fmt.Errorf("%w: normalized result exceeds 128 KiB", ErrInvalid)
	}
	c.Result = compact.Bytes()
	return c, nil
}
