package api

import (
	"net/http"

	"taskforge/internal/queue"
)

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	id, ok := s.jobID(w, r)
	if !ok {
		return
	}
	job, err := s.store.Cancel(r.Context(), id)
	if err != nil {
		s.storeError(w, err)
		return
	}
	status := http.StatusOK
	if job.Status == queue.Running {
		status = http.StatusAccepted
	}
	s.writeJSON(w, status, jobDetail{jobView: viewJob(job), Result: job.Result})
}

func (s *Server) replayJob(w http.ResponseWriter, r *http.Request) {
	id, ok := s.jobID(w, r)
	if !ok {
		return
	}
	var body struct {
		IdempotencyKey string `json:"idempotency_key"`
	}
	if !s.readJSON(w, r, &body) {
		return
	}
	job, created, err := s.store.Replay(r.Context(), id, body.IdempotencyKey)
	if err != nil {
		s.storeError(w, err)
		return
	}
	s.writeSubmission(w, job, created)
}
