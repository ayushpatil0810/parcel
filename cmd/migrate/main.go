// Command migrate applies pending TaskForge migrations to PostgreSQL.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"taskforge/internal/config"
	"taskforge/migrations"
)

func main() {
	if len(os.Args) != 1 {
		slog.Error("migrate takes no arguments")
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	applied, err := run(ctx)
	stop()
	if err != nil {
		slog.Error("migration failed", "error", err)
		os.Exit(1)
	}
	slog.Info("migrations current", "applied", applied)
}

func run(ctx context.Context) (int, error) {
	cfg, err := config.LoadDatabase(os.LookupEnv)
	if err != nil {
		return 0, err
	}
	conn, err := pgx.ParseConfig(cfg.URL)
	if err != nil {
		return 0, errors.New("DATABASE_URL is not a valid PostgreSQL connection string")
	}
	conn.ConnectTimeout = cfg.QueryTimeout

	db := stdlib.OpenDB(*conn)
	defer db.Close()
	db.SetMaxOpenConns(cfg.MaxConns)

	pingCtx, cancelPing := context.WithTimeout(ctx, cfg.QueryTimeout)
	err = db.PingContext(pingCtx)
	cancelPing()
	if err != nil {
		return 0, safeDatabaseError("connect to PostgreSQL", err)
	}

	migrationCtx, cancelMigration := context.WithTimeout(ctx, 2*time.Minute)
	defer cancelMigration()
	applied, err := migrations.Apply(migrationCtx, db)
	if err != nil {
		return applied, safeDatabaseError("apply pending migrations", err)
	}
	return applied, nil
}

func safeDatabaseError(operation string, err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("%s: %w", operation, context.Canceled)
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w", operation, context.DeadlineExceeded)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return fmt.Errorf("%s: PostgreSQL SQLSTATE %s", operation, pgErr.SQLState())
	}
	return fmt.Errorf("%s: check the database connection and migration configuration", operation)
}
