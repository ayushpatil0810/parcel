// Command worker runs TaskForge's trusted example handlers.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"taskforge/internal/config"
	"taskforge/internal/queue"
	"taskforge/internal/retry"
	"taskforge/internal/storage/postgres"
	"taskforge/internal/worker"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if len(os.Args) != 1 {
		logger.Error("worker takes no arguments")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, logger)
	stop()
	if err != nil {
		logger.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	db, err := config.LoadDatabase(os.LookupEnv)
	if err != nil {
		return err
	}
	settings, err := config.LoadWorker(os.LookupEnv)
	if err != nil {
		return err
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return fmt.Errorf("generate worker ID: %w", err)
	}
	var registry worker.Registry
	if err := registry.Register("noop", noop); err != nil {
		return err
	}

	poolConfig, err := pgxpool.ParseConfig(db.URL)
	if err != nil {
		return errors.New("DATABASE_URL is not a valid PostgreSQL connection string")
	}
	poolConfig.MaxConns = int32(db.MaxConns)
	poolConfig.MinConns = 0
	poolConfig.MinIdleConns = 0
	poolConfig.ConnConfig.ConnectTimeout = db.QueryTimeout
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return errors.New("initialize PostgreSQL pool")
	}
	hardStop := false
	defer func() {
		if !hardStop {
			pool.Close()
		}
	}()

	options := worker.Options{
		ID: id.String(), Queues: settings.Queues, Concurrency: settings.Concurrency,
		LeaseTTL: settings.LeaseTTL, RenewInterval: settings.RenewInterval,
		RecoveryInterval: settings.RecoveryInterval,
		QueryTimeout:     db.QueryTimeout, PollInterval: settings.PollInterval,
		DrainGrace: settings.DrainGrace, CleanupTimeout: settings.CleanupTimeout,
		RetryPolicy: retry.Policy{Base: settings.RetryBase, Cap: settings.RetryCap},
	}
	runtime, err := worker.New(options, postgres.New(pool, db.QueryTimeout), registry, logger)
	if err != nil {
		return err
	}
	pingCtx, cancelPing := context.WithTimeout(ctx, db.QueryTimeout)
	err = pool.Ping(pingCtx)
	cancelPing()
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return errors.New("connect to PostgreSQL: check DATABASE_URL and database availability")
	}
	logger.Info("worker started", "worker_id", id, "concurrency", settings.Concurrency, "queues", settings.Queues)
	err = runtime.Run(ctx)
	// Closing a pool can wait for in-flight work. The process exits on hard stop.
	hardStop = errors.Is(err, worker.ErrShutdownDeadline)
	return err
}

func noop(context.Context, queue.Job) (json.RawMessage, error) {
	return json.RawMessage(`{"ok":true}`), nil
}
