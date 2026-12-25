package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"taskforge/internal/queue"
)

// OpenPool configures a bounded process pool without making a startup query.
func OpenPool(ctx context.Context, dsn string, maxConns int, timeout time.Duration) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("DATABASE_URL is not a valid PostgreSQL connection string")
	}
	cfg.MaxConns = int32(maxConns)
	cfg.MinConns = 0
	cfg.MinIdleConns = 0
	cfg.ConnConfig.ConnectTimeout = timeout
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("initialize PostgreSQL pool")
	}
	return pool, nil
}

// CheckSchema checks PostgreSQL connectivity and the version required by the service.
func (s *Store) CheckSchema(ctx context.Context, expected int64) error {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	var version int64
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(max(version_id), 0)
		FROM public.goose_db_version WHERE is_applied`).Scan(&version)
	if err != nil {
		return databaseError("check PostgreSQL schema version", err)
	}
	if version != expected {
		return fmt.Errorf("PostgreSQL schema version is %d, expected %d", version, expected)
	}
	return nil
}

func databaseError(operation string, err error) error {
	var connectErr *pgconn.ConnectError
	var pgErr *pgconn.PgError
	if errors.As(err, &connectErr) || pgconn.Timeout(err) ||
		(errors.As(err, &pgErr) && (strings.HasPrefix(pgErr.Code, "08") || pgErr.Code == "57P01" || pgErr.Code == "57P03")) {
		return fmt.Errorf("%w: %s: %w", queue.ErrUnavailable, operation, err)
	}
	return fmt.Errorf("%s: %w", operation, err)
}
