package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"

	"taskforge/internal/queue"
)

type submitRequest struct {
	Type           string          `json:"type"`
	Queue          *string         `json:"queue"`
	Payload        json.RawMessage `json:"payload"`
	Priority       *int            `json:"priority"`
	MaxAttempts    *int            `json:"max_attempts"`
	TimeoutSeconds *int            `json:"timeout_seconds"`
	RunAt          *time.Time      `json:"run_at"`
	IdempotencyKey *string         `json:"idempotency_key"`
}

type jobView struct {
	ID                string       `json:"id"`
	Type              string       `json:"type"`
	Queue             string       `json:"queue"`
	Status            queue.Status `json:"status"`
	Priority          int          `json:"priority"`
	Attempts          int          `json:"attempts"`
	MaxAttempts       int          `json:"max_attempts"`
	TimeoutSeconds    int          `json:"timeout_seconds"`
	RunAt             time.Time    `json:"run_at"`
	CreatedAt         time.Time    `json:"created_at"`
	UpdatedAt         time.Time    `json:"updated_at"`
	CompletedAt       *time.Time   `json:"completed_at"`
	CancelRequestedAt *time.Time   `json:"cancel_requested_at"`
	LastError         *string      `json:"last_error"`
	ReplayOf          *string      `json:"replay_of"`
}

type jobDetail struct {
	jobView
	Payload json.RawMessage `json:"payload,omitempty"`
	Result  json.RawMessage `json:"result"`
}

func viewJob(job queue.Job) jobView {
	return jobView{
		ID: job.ID, Type: job.Type, Queue: job.Queue, Status: job.Status,
		Priority: job.Priority, Attempts: job.Attempts, MaxAttempts: job.MaxAttempts, TimeoutSeconds: job.TimeoutSeconds,
		RunAt: job.RunAt, CreatedAt: job.CreatedAt, UpdatedAt: job.UpdatedAt, CompletedAt: job.CompletedAt,
		CancelRequestedAt: job.CancelRequestedAt, LastError: job.LastError, ReplayOf: job.ReplayOf,
	}
}

func (s *Server) enqueue(w http.ResponseWriter, r *http.Request) {
	var body submitRequest
	if !s.readJSON(w, r, &body) {
		return
	}
	input := queue.Submission{
		Type: body.Type, Payload: body.Payload, Priority: body.Priority, MaxAttempts: body.MaxAttempts,
		TimeoutSeconds: body.TimeoutSeconds, RunAt: body.RunAt, IdempotencyKey: body.IdempotencyKey,
	}
	if body.Queue != nil {
		if !queue.ValidName(*body.Queue) {
			s.writeError(w, http.StatusBadRequest, "invalid_request", "queue must be a valid name")
			return
		}
		input.Queue = *body.Queue
	}
	job, created, err := s.store.Enqueue(r.Context(), input)
	if err != nil {
		s.storeError(w, err)
		return
	}
	s.writeSubmission(w, job, created)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	id, ok := s.jobID(w, r)
	if !ok {
		return
	}
	job, err := s.store.Get(r.Context(), id)
	if err != nil {
		s.storeError(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, jobDetail{jobView: viewJob(job), Payload: job.Payload, Result: job.Result})
}

func (s *Server) jobID(w http.ResponseWriter, r *http.Request) (string, bool) {
	raw := r.PathValue("id")
	id, err := uuid.Parse(raw)
	if len(raw) != 36 || err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_request", "job id must be a UUID")
		return "", false
	}
	return id.String(), true
}

func (s *Server) writeSubmission(w http.ResponseWriter, job queue.Job, created bool) {
	status := http.StatusOK
	if created {
		status = http.StatusCreated
		w.Header().Set("Location", "/api/v1/jobs/"+job.ID)
		if s.options.Observer != nil {
			s.options.Observer.Enqueued()
		}
	}
	s.writeJSON(w, status, jobDetail{jobView: viewJob(job), Result: job.Result})
}
