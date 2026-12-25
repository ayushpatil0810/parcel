// Package api exposes the TaskForge HTTP producer interface.
package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"taskforge/internal/queue"
)

const requestIDHeader = "X-Request-ID"

// Store is the queue boundary used by HTTP handlers.
type Store interface {
	Enqueue(context.Context, queue.Submission) (queue.Job, bool, error)
	Get(context.Context, string) (queue.Job, error)
	Cancel(context.Context, string) (queue.Job, error)
	Replay(context.Context, string, string) (queue.Job, bool, error)
	List(context.Context, queue.JobFilter) ([]queue.Job, *queue.TimeCursor, error)
	ListAttempts(context.Context, string, int, int) ([]queue.Attempt, *int, error)
	ListQueues(context.Context, string, int) ([]queue.QueueStats, *string, error)
	ListWorkers(context.Context, *queue.TimeCursor, int, time.Duration) ([]queue.WorkerInfo, *queue.TimeCursor, error)
}

// Observer records bounded request and submission metrics.
type Observer interface {
	Request(route, method string, status int, elapsed time.Duration)
	Enqueued()
	DatabaseError()
}

// Options configures authentication, readiness, and request deadlines.
type Options struct {
	Token            string
	Insecure         bool
	RequestTimeout   time.Duration
	Readiness        func(context.Context) error
	WorkerStaleAfter time.Duration
	Observer         Observer
}

// Server routes authenticated HTTP requests to the durable queue.
type Server struct {
	store     Store
	options   Options
	tokenHash [sha256.Size]byte
	logger    *slog.Logger
	mux       *http.ServeMux
}

// New builds the HTTP handler. The listener must restrict insecure mode to loopback.
func New(store Store, options Options, logger *slog.Logger) (*Server, error) {
	if store == nil || logger == nil || options.Readiness == nil || options.RequestTimeout <= 0 {
		return nil, errors.New("HTTP server requires a store, logger, readiness check, and request timeout")
	}
	if !options.Insecure && options.Token == "" {
		return nil, errors.New("HTTP server requires a bearer token")
	}
	if options.WorkerStaleAfter == 0 {
		options.WorkerStaleAfter = 30 * time.Second
	}
	s := &Server{store: store, options: options, tokenHash: sha256.Sum256([]byte(options.Token)), logger: logger, mux: http.NewServeMux()}
	s.options.Token = ""
	s.mux.HandleFunc("/api/v1/jobs", s.jobs)
	s.mux.HandleFunc("/api/v1/jobs/{id}", s.method(http.MethodGet, s.getJob))
	s.mux.HandleFunc("/api/v1/jobs/{id}/cancel", s.method(http.MethodPost, s.cancelJob))
	s.mux.HandleFunc("/api/v1/jobs/{id}/retry", s.method(http.MethodPost, s.replayJob))
	s.mux.HandleFunc("/api/v1/jobs/{id}/attempts", s.method(http.MethodGet, s.listAttempts))
	s.mux.HandleFunc("/api/v1/queues", s.method(http.MethodGet, s.listQueues))
	s.mux.HandleFunc("/api/v1/workers", s.method(http.MethodGet, s.listWorkers))
	s.mux.HandleFunc("/healthz", s.method(http.MethodGet, s.health))
	s.mux.HandleFunc("/readyz", s.method(http.MethodGet, s.ready))
	s.mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		s.writeError(w, http.StatusNotFound, "not_found", "resource not found")
	})
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID := uuid.NewString()
	w.Header().Set(requestIDHeader, requestID)
	ctx, cancel := context.WithTimeout(r.Context(), s.options.RequestTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	response := &requestResponse{ResponseWriter: w}
	started := time.Now()
	defer func() {
		route, method := r.Pattern, r.Method
		if route == "" {
			route = "unmatched"
		}
		if method != http.MethodGet && method != http.MethodPost {
			method = "OTHER"
		}
		s.logger.Info("HTTP request", "request_id", requestID, "route", route, "method", method,
			"status", response.status, "duration", time.Since(started))
		if s.options.Observer != nil {
			s.options.Observer.Request(route, method, response.status, time.Since(started))
		}
	}()
	w = response
	if strings.HasPrefix(r.URL.Path, "/api/v1/") && !s.options.Insecure && !s.authorized(r) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		s.writeError(w, http.StatusUnauthorized, "unauthorized", "valid bearer authentication is required")
		return
	}
	s.mux.ServeHTTP(w, r)
}

type requestResponse struct {
	http.ResponseWriter
	status int
}

func (r *requestResponse) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
		r.ResponseWriter.WriteHeader(code)
	}
}

func (r *requestResponse) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(data)
}

func (s *Server) authorized(r *http.Request) bool {
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return false
	}
	scheme, token, found := strings.Cut(headers[0], " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" || len(token) > 1024 {
		return false
	}
	hash := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(s.tokenHash[:], hash[:]) == 1
}

func (s *Server) method(method string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
			s.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
			return
		}
		next(w, r)
	}
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.options.Readiness(r.Context()); err != nil {
		s.writeError(w, http.StatusServiceUnavailable, "unavailable", "service is not ready")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}
