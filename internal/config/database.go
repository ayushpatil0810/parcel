package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Database holds the connection settings shared by TaskForge commands.
type Database struct {
	URL          string
	MaxConns     int
	QueryTimeout time.Duration
}

// LoadDatabase reads database settings and validates them before any network work.
func LoadDatabase(lookup func(string) (string, bool)) (Database, error) {
	url, _ := lookup("DATABASE_URL")
	if strings.TrimSpace(url) == "" {
		return Database{}, errors.New("DATABASE_URL is required")
	}

	cfg := Database{URL: url, MaxConns: 16, QueryTimeout: 3 * time.Second}
	if value, ok := lookup("DB_MAX_CONNS"); ok {
		maxConns, err := strconv.Atoi(value)
		if err != nil || maxConns < 1 || maxConns > 1024 {
			return Database{}, errors.New("DB_MAX_CONNS must be an integer between 1 and 1024")
		}
		cfg.MaxConns = maxConns
	}
	if value, ok := lookup("DB_QUERY_TIMEOUT"); ok {
		timeout, err := time.ParseDuration(value)
		if err != nil || timeout <= 0 || timeout > time.Minute {
			return Database{}, fmt.Errorf("DB_QUERY_TIMEOUT must be a duration greater than zero and at most %s", time.Minute)
		}
		cfg.QueryTimeout = timeout
	}
	return cfg, nil
}
