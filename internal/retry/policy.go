// Package retry implements the queue's bounded retry schedule.
package retry

import (
	"errors"
	"time"
)

// MaxDelay bounds how far a failed attempt can be rescheduled.
const MaxDelay = 24 * time.Hour

// Policy applies capped exponential backoff with equal jitter.
type Policy struct {
	Base time.Duration
	Cap  time.Duration
}

// Validate checks the configuration before workers use the policy.
func (p Policy) Validate() error {
	if p.Base < 2*time.Microsecond || p.Cap < p.Base || p.Cap > MaxDelay {
		return errors.New("retry delay must start at 2 microseconds or more and cap at or below 24 hours")
	}
	return nil
}

// Delay returns the delay after an attempt, starting with attempt one.
// The policy must be valid. Sample returns a uniform duration in [0, bound).
func (p Policy) Delay(attempt int, sample func(time.Duration) time.Duration) time.Duration {
	ceiling := p.Base
	for i := 1; i < attempt && ceiling < p.Cap; i++ {
		if ceiling > p.Cap/2 {
			ceiling = p.Cap
			break
		}
		ceiling *= 2
	}
	half := ceiling / 2
	return half + sample(ceiling-half+1)
}
