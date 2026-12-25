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

	"taskforge/internal/config"
	"taskforge/internal/observability"
	"taskforge/internal/queue"
	"taskforge/internal/retry"
	"taskforge/internal/storage/postgres"
	"taskforge/internal/worker"
	"taskforge/migrations"
)

func main() {
	logger, err := observability.Logger(os.Stderr, os.Getenv("LOG_LEVEL"))
	if err != nil {
		slog.Error("worker logger configuration failed", "error", err)
		os.Exit(2)
	}
	if len(os.Args) != 1 {
		logger.Error("worker takes no arguments")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = run(ctx, logger)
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
	opsAddr, err := config.OpsAddress(os.LookupEnv, "127.0.0.1:9091")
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
	if err := registry.Register("generate_report", generateReport); err != nil {
		return err
	}
	if source := os.Getenv("REPORT_SOURCE_URL"); source != "" {
		handler, err := reportSource(source)
		if err != nil {
			return err
		}
		if err := registry.Register("fetch_report", handler); err != nil {
			return err
		}
	}

	pool, err := postgres.OpenPool(ctx, db.URL, db.MaxConns, db.QueryTimeout)
	if err != nil {
		return err
	}
	hardStop := false
	defer func() {
		if !hardStop {
			pool.Close()
		}
	}()

	metrics := observability.NewMetrics(settings.Concurrency, false)
	options := worker.Options{
		ID: id.String(), Queues: settings.Queues, Concurrency: settings.Concurrency,
		LeaseTTL: settings.LeaseTTL, RenewInterval: settings.RenewInterval,
		RecoveryInterval:  settings.RecoveryInterval,
		HeartbeatInterval: settings.HeartbeatInterval,
		QueryTimeout:      db.QueryTimeout, PollInterval: settings.PollInterval,
		DrainGrace: settings.DrainGrace, CleanupTimeout: settings.CleanupTimeout,
		RetryPolicy: retry.Policy{Base: settings.RetryBase, Cap: settings.RetryCap},
		Observer:    metrics,
	}
	store := postgres.New(pool, db.QueryTimeout)
	runtime, err := worker.New(options, store, registry, logger)
	if err != nil {
		return err
	}
	err = store.CheckSchema(ctx, migrations.SchemaVersion)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return errors.New("check PostgreSQL: verify database availability and apply TaskForge migrations")
	}
	ready := func(requestCtx context.Context) error {
		if ctx.Err() != nil || !runtime.Ready() {
			return errors.New("worker is not ready")
		}
		return store.CheckSchema(requestCtx, migrations.SchemaVersion)
	}
	opsRoutes := observability.HealthRoutes(ready, logger)
	opsRoutes.Handle("GET /metrics", metrics.Handler())
	ops, err := observability.Listen(ctx, opsAddr, opsRoutes, logger)
	if err != nil {
		return err
	}
	defer func() {
		if !hardStop {
			if err := ops.Close(); err != nil {
				logger.Warn("operations listener shutdown failed")
			}
		}
	}()
	err = runtime.Run(ctx)
	// Closing a pool can wait for in-flight work. The process exits on hard stop.
	hardStop = errors.Is(err, worker.ErrShutdownDeadline)
	return err
}

func noop(context.Context, queue.Job) (json.RawMessage, error) {
	return json.RawMessage(`{"ok":true}`), nil
}
