package config

import (
	"slices"
	"testing"
	"time"
)

func TestLoadWorker(t *testing.T) {
	defaults, err := LoadWorker(func(string) (string, bool) { return "", false })
	if err != nil || !slices.Equal(defaults.Queues, []string{"default"}) ||
		defaults.Concurrency != 8 || defaults.LeaseTTL != 30*time.Second || defaults.RenewInterval != 10*time.Second ||
		defaults.PollInterval != 250*time.Millisecond || defaults.DrainGrace != 30*time.Second ||
		defaults.CleanupTimeout != 5*time.Second {
		t.Fatalf("unexpected worker defaults: %+v, error=%v", defaults, err)
	}
	env := map[string]string{"WORKER_QUEUES": "reports, email", "WORKER_CONCURRENCY": "2", "POLL_INTERVAL": "20ms"}
	configured, err := LoadWorker(func(key string) (string, bool) {
		value, exists := env[key]
		return value, exists
	})
	if err != nil || !slices.Equal(configured.Queues, []string{"reports", "email"}) ||
		configured.Concurrency != 2 || configured.PollInterval != 20*time.Millisecond {
		t.Fatalf("unexpected worker overrides: %+v, error=%v", configured, err)
	}
}
