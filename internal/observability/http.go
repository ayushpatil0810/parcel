package observability

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// HealthRoutes builds the private process health and readiness routes.
func HealthRoutes(ready func(context.Context) error, logger *slog.Logger) *http.ServeMux {
	mux := http.NewServeMux()
	respond := func(w http.ResponseWriter, code int, body string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if _, err := io.WriteString(w, body); err != nil {
			logger.Debug("operations response write failed")
		}
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, http.StatusOK, "{\"status\":\"ok\"}\n")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := ready(ctx); err != nil {
			respond(w, http.StatusServiceUnavailable, "{\"status\":\"unavailable\"}\n")
			return
		}
		respond(w, http.StatusOK, "{\"status\":\"ready\"}\n")
	})
	return mux
}

// Listen starts a bounded listener for private operational requests.
func Listen(ctx context.Context, addr string, handler http.Handler, logger *slog.Logger) (*http.Server, error) {
	var config net.ListenConfig
	listener, err := config.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen for operations: %w", err)
	}
	server := &http.Server{
		Handler: handler, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 3 * time.Second,
		WriteTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8 << 10,
	}
	logger.Info("operations listener started", "address", listener.Addr().String())
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("operations listener stopped unexpectedly")
		}
	}()
	return server, nil
}
