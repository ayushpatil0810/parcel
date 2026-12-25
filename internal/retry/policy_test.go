package retry

import (
	"math"
	"testing"
	"time"
)

func TestDelayUsesEqualJitterAndSaturates(t *testing.T) {
	policy := Policy{Base: time.Second, Cap: 5 * time.Second}
	for _, tt := range []struct {
		attempt int
		maximum time.Duration
	}{
		{1, time.Second},
		{2, 2 * time.Second},
		{3, 4 * time.Second},
		{4, 5 * time.Second},
		{math.MaxInt, 5 * time.Second},
	} {
		minimum := policy.Delay(tt.attempt, func(time.Duration) time.Duration { return 0 })
		maximum := policy.Delay(tt.attempt, func(bound time.Duration) time.Duration { return bound - 1 })
		if minimum != tt.maximum/2 || maximum != tt.maximum {
			t.Fatalf("attempt %d delay range = [%s, %s], want [%s, %s]", tt.attempt, minimum, maximum, tt.maximum/2, tt.maximum)
		}
	}
}

func TestPolicyValidation(t *testing.T) {
	for _, policy := range []Policy{
		{},
		{Base: time.Second, Cap: time.Millisecond},
		{Base: time.Second, Cap: MaxDelay + time.Second},
	} {
		if err := policy.Validate(); err == nil {
			t.Fatalf("invalid policy accepted: %+v", policy)
		}
	}
}
