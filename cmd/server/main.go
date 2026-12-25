// Command server runs the TaskForge producer API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"taskforge/internal/api"
	"taskforge/internal/config"
	"taskforge/internal/observability"
	"taskforge/internal/storage/postgres"
	"taskforge/migrations"
)

func main() {
	logger, err := observability.Logger(os.Stderr, os.Getenv("LOG_LEVEL"))
	if err != nil {
		slog.Error("HTTP logger configuration failed", "error", err)
		os.Exit(2)
	}
	if len(os.Args) != 1 {
		logger.Error("server takes no arguments")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = run(ctx, logger)
	stop()
	if err != nil {
		logger.Error("HTTP server stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	settings, err := config.LoadHTTP(os.LookupEnv)
	if err != nil {
		return err
	}
	db, err := config.LoadDatabase(os.LookupEnv)
	if err != nil {
		return err
	}
	opsAddr, err := config.OpsAddress(os.LookupEnv, "127.0.0.1:9090")
	if err != nil {
		return err
	}
	pool, err := postgres.OpenPool(ctx, db.URL, db.MaxConns, db.QueryTimeout)
	if err != nil {
		return err
	}
	defer pool.Close()
	store := postgres.New(pool, db.QueryTimeout)
	metrics := observability.NewMetrics(0, settings.AggregateMetrics)
	if settings.AggregateMetrics {
		refreshCtx, stopRefresh := context.WithCancel(ctx)
		refreshDone := make(chan struct{})
		go func() {
			defer close(refreshDone)
			metrics.RefreshQueues(refreshCtx, store.Backlog, logger)
		}()
		defer func() {
			stopRefresh()
			<-refreshDone
		}()
	}
	ready := func(requestCtx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return store.CheckSchema(requestCtx, migrations.SchemaVersion)
	}
	handler, err := api.New(store, api.Options{
		Token: settings.Token, Insecure: settings.Insecure, RequestTimeout: settings.RequestTimeout,
		WorkerStaleAfter: settings.WorkerStaleAfter,
		Readiness:        ready,
		Observer:         metrics,
	}, logger)
	if err != nil {
		return err
	}
	opsRoutes := observability.HealthRoutes(ready, logger)
	opsRoutes.Handle("GET /metrics", metrics.Handler())
	ops, err := observability.Listen(ctx, opsAddr, opsRoutes, logger)
	if err != nil {
		return err
	}
	defer func() {
		if err := ops.Close(); err != nil {
			logger.Warn("operations listener shutdown failed")
		}
	}()
	var netConfig net.ListenConfig
	listener, err := netConfig.Listen(ctx, "tcp", settings.Addr)
	if err != nil {
		return fmt.Errorf("listen for HTTP: %w", err)
	}
	server := &http.Server{
		Handler: handler, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: settings.RequestTimeout + 10*time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10,
	}
	logger.Info("HTTP server started", "address", listener.Addr().String())
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()
	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}
	drainCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(drainCtx); err != nil {
		return errors.Join(fmt.Errorf("drain HTTP server: %w", err), server.Close())
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
