package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"taskforge/internal/queue"
)

// Worker holds the worker command's environment settings.
type Worker struct {
	Queues            []string
	Concurrency       int
	LeaseTTL          time.Duration
	RenewInterval     time.Duration
	RecoveryInterval  time.Duration
	HeartbeatInterval time.Duration
	PollInterval      time.Duration
	DrainGrace        time.Duration
	CleanupTimeout    time.Duration
	RetryBase         time.Duration
	RetryCap          time.Duration
}

// LoadWorker reads optional worker settings.
func LoadWorker(lookup func(string) (string, bool)) (Worker, error) {
	cfg := Worker{
		Queues: []string{queue.DefaultQueue}, Concurrency: 8,
		LeaseTTL: 30 * time.Second, RenewInterval: 10 * time.Second, PollInterval: 250 * time.Millisecond,
		RecoveryInterval:  5 * time.Second,
		HeartbeatInterval: 10 * time.Second,
		DrainGrace:        30 * time.Second, CleanupTimeout: 5 * time.Second,
		RetryBase: time.Second, RetryCap: 5 * time.Minute,
	}
	if value, ok := lookup("WORKER_QUEUES"); ok {
		cfg.Queues = strings.Split(value, ",")
		for i := range cfg.Queues {
			cfg.Queues[i] = strings.TrimSpace(cfg.Queues[i])
		}
	}
	if value, ok := lookup("WORKER_CONCURRENCY"); ok {
		count, err := strconv.Atoi(value)
		if err != nil || count < 1 || count > queue.MaxWorkerConcurrency {
			return Worker{}, fmt.Errorf("WORKER_CONCURRENCY must be an integer between 1 and %d", queue.MaxWorkerConcurrency)
		}
		cfg.Concurrency = count
	}
	for _, setting := range []struct {
		key    string
		target *time.Duration
	}{
		{"LEASE_TTL", &cfg.LeaseTTL},
		{"LEASE_RENEW_INTERVAL", &cfg.RenewInterval},
		{"RECOVERY_INTERVAL", &cfg.RecoveryInterval},
		{"WORKER_HEARTBEAT_INTERVAL", &cfg.HeartbeatInterval},
		{"POLL_INTERVAL", &cfg.PollInterval},
		{"SHUTDOWN_GRACE", &cfg.DrainGrace},
		{"SHUTDOWN_CLEANUP", &cfg.CleanupTimeout},
		{"RETRY_BASE", &cfg.RetryBase},
		{"RETRY_CAP", &cfg.RetryCap},
	} {
		if value, ok := lookup(setting.key); ok {
			duration, err := time.ParseDuration(value)
			if err != nil || duration <= 0 {
				return Worker{}, fmt.Errorf("%s must be a positive duration", setting.key)
			}
			*setting.target = duration
		}
	}
	return cfg, nil
}
