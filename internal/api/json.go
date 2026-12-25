package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"taskforge/internal/queue"
)

const maxBodyBytes = 256 << 10

type errorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

type errorEnvelope struct {
	Error errorDetail `json:"error"`
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		s.logger.Error("encode HTTP response", "request_id", w.Header().Get(requestIDHeader))
		s.writeError(w, http.StatusInternalServerError, "internal_error", "unexpected service error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(append(data, '\n')); err != nil {
		s.logger.Debug("HTTP response write failed", "request_id", w.Header().Get(requestIDHeader))
	}
}

func (s *Server) writeError(w http.ResponseWriter, status int, code, message string) {
	s.writeJSON(w, status, errorEnvelope{Error: errorDetail{code, message, w.Header().Get(requestIDHeader)}})
}

func (s *Server) storeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, queue.ErrInvalid):
		message := strings.TrimPrefix(err.Error(), queue.ErrInvalid.Error()+": ")
		s.writeError(w, http.StatusBadRequest, "invalid_request", message)
	case errors.Is(err, queue.ErrNotFound):
		s.writeError(w, http.StatusNotFound, "not_found", "job not found")
	case errors.Is(err, queue.ErrIdempotencyConflict):
		s.writeError(w, http.StatusConflict, "idempotency_conflict", "key already used with different input")
	case errors.Is(err, queue.ErrInvalidTransition):
		s.writeError(w, http.StatusConflict, "invalid_transition", "job state does not allow this operation")
	case errors.Is(err, queue.ErrUnavailable), errors.Is(err, context.DeadlineExceeded):
		if s.options.Observer != nil {
			s.options.Observer.DatabaseError()
		}
		s.writeError(w, http.StatusServiceUnavailable, "unavailable", "queue storage is temporarily unavailable")
	default:
		s.logger.Error("queue request failed", "request_id", w.Header().Get(requestIDHeader))
		s.writeError(w, http.StatusInternalServerError, "internal_error", "unexpected service error")
	}
}

func (s *Server) readJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		s.writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "application/json is required")
		return false
	}
	if r.ContentLength > maxBodyBytes {
		s.writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "body exceeds 256 KiB")
		return false
	}
	underlying := w
	if wrapped, ok := w.(*requestResponse); ok {
		underlying = wrapped.ResponseWriter
	}
	r.Body = http.MaxBytesReader(underlying, r.Body, maxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	err = decoder.Decode(destination)
	if err == nil {
		err = decoder.Decode(new(json.RawMessage))
		if errors.Is(err, io.EOF) {
			return true
		}
	}
	var oversized *http.MaxBytesError
	if errors.As(err, &oversized) {
		s.writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "body exceeds 256 KiB")
	} else {
		s.writeError(w, http.StatusBadRequest, "invalid_request", "body must contain one valid JSON object with known fields")
	}
	return false
}
