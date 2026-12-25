package api

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"taskforge/internal/queue"
)

type page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func (s *Server) jobs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		s.enqueue(w, r)
	case http.MethodGet:
		s.listJobs(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		s.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	}
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	query, limit, ok := s.pageQuery(w, r, "queue", "type", "status")
	if !ok {
		return
	}
	before, ok := s.timeCursor(w, query.Get("cursor"))
	if !ok {
		return
	}
	filter := queue.JobFilter{
		Queue: query.Get("queue"), Type: query.Get("type"), Status: queue.Status(query.Get("status")),
		Limit: limit, Before: before,
	}
	rows, next, err := s.store.List(r.Context(), filter)
	if err != nil {
		s.storeError(w, err)
		return
	}
	items := make([]jobView, 0, len(rows))
	for _, job := range rows {
		items = append(items, viewJob(job))
	}
	s.writeJSON(w, http.StatusOK, page[jobView]{Items: items, NextCursor: encodeTimeCursor(next)})
}

type attemptView struct {
	JobID      string               `json:"job_id"`
	Number     int                  `json:"attempt_number"`
	WorkerID   string               `json:"worker_id"`
	StartedAt  time.Time            `json:"started_at"`
	FinishedAt *time.Time           `json:"finished_at"`
	Outcome    queue.AttemptOutcome `json:"outcome"`
	Error      *string              `json:"error_summary"`
}

func (s *Server) listAttempts(w http.ResponseWriter, r *http.Request) {
	id, ok := s.jobID(w, r)
	if !ok {
		return
	}
	query, limit, ok := s.pageQuery(w, r)
	if !ok {
		return
	}
	after := 0
	if cursor := query.Get("cursor"); cursor != "" {
		number, err := strconv.Atoi(cursor)
		if err != nil || number < 1 || number > 25 {
			s.writeError(w, http.StatusBadRequest, "invalid_request", "invalid attempt cursor")
			return
		}
		after = number
	}
	attempts, next, err := s.store.ListAttempts(r.Context(), id, after, limit)
	if err != nil {
		s.storeError(w, err)
		return
	}
	items := make([]attemptView, 0, len(attempts))
	for _, a := range attempts {
		items = append(items, attemptView{a.JobID, a.Number, a.Owner.WorkerID, a.StartedAt, a.FinishedAt, a.Outcome, a.Error})
	}
	var cursor *string
	if next != nil {
		encoded := strconv.Itoa(*next)
		cursor = &encoded
	}
	s.writeJSON(w, http.StatusOK, page[attemptView]{Items: items, NextCursor: cursor})
}

type queueView struct {
	Name                   string  `json:"queue"`
	Pending                int64   `json:"pending"`
	DuePending             int64   `json:"due_pending"`
	Running                int64   `json:"running"`
	Succeeded              int64   `json:"succeeded"`
	DeadLetter             int64   `json:"dead_letter"`
	Cancelled              int64   `json:"cancelled"`
	OldestDueJobAgeSeconds float64 `json:"oldest_due_job_age_seconds"`
}

func (s *Server) listQueues(w http.ResponseWriter, r *http.Request) {
	query, limit, ok := s.pageQuery(w, r)
	if !ok {
		return
	}
	queues, next, err := s.store.ListQueues(r.Context(), query.Get("cursor"), limit)
	if err != nil {
		s.storeError(w, err)
		return
	}
	items := make([]queueView, 0, len(queues))
	for _, q := range queues {
		items = append(items, queueView(q))
	}
	s.writeJSON(w, http.StatusOK, page[queueView]{Items: items, NextCursor: next})
}

type workerView struct {
	ID          string    `json:"id"`
	Queues      []string  `json:"queues"`
	Concurrency int       `json:"concurrency"`
	StartedAt   time.Time `json:"started_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	Alive       bool      `json:"alive"`
}

func (s *Server) listWorkers(w http.ResponseWriter, r *http.Request) {
	query, limit, ok := s.pageQuery(w, r)
	if !ok {
		return
	}
	before, ok := s.timeCursor(w, query.Get("cursor"))
	if !ok {
		return
	}
	workers, next, err := s.store.ListWorkers(r.Context(), before, limit, s.options.WorkerStaleAfter)
	if err != nil {
		s.storeError(w, err)
		return
	}
	items := make([]workerView, 0, len(workers))
	for _, worker := range workers {
		items = append(items, workerView(worker))
	}
	s.writeJSON(w, http.StatusOK, page[workerView]{Items: items, NextCursor: encodeTimeCursor(next)})
}

func (s *Server) pageQuery(w http.ResponseWriter, r *http.Request, filters ...string) (url.Values, int, bool) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "invalid_request", "invalid query parameters")
		return nil, 0, false
	}
	for key, values := range query {
		if len(values) != 1 || (key != "limit" && key != "cursor" && !slices.Contains(filters, key)) {
			s.writeError(w, http.StatusBadRequest, "invalid_request", "unknown or repeated query parameter")
			return nil, 0, false
		}
	}
	limit := queue.DefaultPageSize
	if query.Has("limit") {
		limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > queue.MaxPageSize {
			s.writeError(w, http.StatusBadRequest, "invalid_request", "limit must be between 1 and 100")
			return nil, 0, false
		}
	}
	return query, limit, true
}

func encodeTimeCursor(cursor *queue.TimeCursor) *string {
	if cursor == nil {
		return nil
	}
	value := base64.RawURLEncoding.EncodeToString([]byte(cursor.Time.Format(time.RFC3339Nano) + "|" + cursor.ID))
	return &value
}

func (s *Server) timeCursor(w http.ResponseWriter, value string) (*queue.TimeCursor, bool) {
	if value == "" {
		return nil, true
	}
	if len(value) <= 128 {
		decoded, err := base64.RawURLEncoding.DecodeString(value)
		timestamp, rawID, found := strings.Cut(string(decoded), "|")
		at, timeErr := time.Parse(time.RFC3339Nano, timestamp)
		id, idErr := uuid.Parse(rawID)
		if err == nil && found && timeErr == nil && len(rawID) == 36 && idErr == nil {
			return &queue.TimeCursor{Time: at, ID: id.String()}, true
		}
	}
	s.writeError(w, http.StatusBadRequest, "invalid_request", "invalid page cursor")
	return nil, false
}
