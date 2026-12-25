package config

import (
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// HTTP configures the producer API listener and request boundary.
type HTTP struct {
	Addr             string
	Token            string
	Insecure         bool
	RequestTimeout   time.Duration
	WorkerStaleAfter time.Duration
	AggregateMetrics bool
}

// LoadHTTP validates listener, authentication, and request-timeout configuration.
func LoadHTTP(lookup func(string) (string, bool)) (HTTP, error) {
	cfg := HTTP{Addr: "127.0.0.1:8080", RequestTimeout: 5 * time.Second, WorkerStaleAfter: 30 * time.Second, AggregateMetrics: true}
	if value, ok := lookup("HTTP_ADDR"); ok {
		cfg.Addr = value
	}
	host, port, err := net.SplitHostPort(cfg.Addr)
	_, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil {
		return HTTP{}, errors.New("HTTP_ADDR must be a host and numeric port")
	}
	if value, ok := lookup("DEV_INSECURE"); ok {
		cfg.Insecure, err = strconv.ParseBool(value)
		if err != nil {
			return HTTP{}, errors.New("DEV_INSECURE must be a boolean")
		}
	}
	if cfg.Insecure {
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Unmap().IsLoopback() {
			return HTTP{}, errors.New("DEV_INSECURE requires a loopback IP in HTTP_ADDR")
		}
	}
	cfg.Token, _ = lookup("API_TOKEN")
	if !cfg.Insecure && (cfg.Token == "" || len(cfg.Token) > 1024 || strings.IndexFunc(cfg.Token, func(r rune) bool {
		return r < '!' || r > '~'
	}) >= 0) {
		return HTTP{}, errors.New("API_TOKEN must contain 1 to 1024 visible ASCII characters")
	}
	if value, ok := lookup("HTTP_REQUEST_TIMEOUT"); ok {
		cfg.RequestTimeout, err = time.ParseDuration(value)
		if err != nil || cfg.RequestTimeout <= 0 || cfg.RequestTimeout > time.Minute {
			return HTTP{}, errors.New("HTTP_REQUEST_TIMEOUT must be positive and at most one minute")
		}
	}
	if value, ok := lookup("WORKER_STALE_AFTER"); ok {
		cfg.WorkerStaleAfter, err = time.ParseDuration(value)
		if err != nil || cfg.WorkerStaleAfter <= 0 || cfg.WorkerStaleAfter > 24*time.Hour {
			return HTTP{}, errors.New("WORKER_STALE_AFTER must be positive and at most 24 hours")
		}
	}
	if value, ok := lookup("METRICS_DB_AGGREGATES"); ok {
		cfg.AggregateMetrics, err = strconv.ParseBool(value)
		if err != nil {
			return HTTP{}, errors.New("METRICS_DB_AGGREGATES must be a boolean")
		}
	}
	return cfg, nil
}
