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
	"taskforge/internal/storage/postgres"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if len(os.Args) != 1 {
		logger.Error("server takes no arguments")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, logger)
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
	pool, err := postgres.OpenPool(ctx, db.URL, db.MaxConns, db.QueryTimeout)
	if err != nil {
		return err
	}
	defer pool.Close()
	store := postgres.New(pool, db.QueryTimeout)

	handler, err := api.New(store, api.Options{
		Token: settings.Token, Insecure: settings.Insecure, RequestTimeout: settings.RequestTimeout,
		WorkerStaleAfter: settings.WorkerStaleAfter,
		Readiness: func(requestCtx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return store.Ping(requestCtx)
		},
	}, logger)
	if err != nil {
		return err
	}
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
