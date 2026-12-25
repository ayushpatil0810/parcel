//go:build integration

package api

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"taskforge/internal/queue"
)

func TestHTTPListsJobsAttemptsQueuesAndWorkers(t *testing.T) {
	server, store := integrationAPI(t)
	const workerID = "8e8203ef-01eb-46d5-b980-023a331e2178"
	original, _, err := store.Enqueue(t.Context(), queue.Submission{Type: "report", Queue: "reports", Payload: []byte(`{"secret":"payload fixture"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Enqueue(t.Context(), queue.Submission{Type: "mail", Queue: "email", Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	claim := func() queue.Job {
		t.Helper()
		job, ok, err := store.Claim(t.Context(), []string{"reports"}, workerID, time.Minute)
		if err != nil || !ok || job.Lease == nil || job.ID != original.ID {
			t.Fatalf("claim before listing returned job=%s, claimed=%t, error=%v", job.ID, ok, err)
		}
		return job
	}
	job := claim()
	if _, err := store.Finish(t.Context(), job.ID, job.Lease.Owner, queue.Completion{
		ErrorSummary: "temporary failure", RetryDelay: time.Microsecond,
	}); err != nil {
		t.Fatal(err)
	}
	job = claim()
	if _, err := store.Finish(t.Context(), job.ID, job.Lease.Owner, queue.Completion{Result: []byte(`{"ok":true}`)}); err != nil {
		t.Fatal(err)
	}
	secondWorker := "f757a5f4-1353-4142-ba04-11065ce731b7"
	if err := store.Heartbeat(t.Context(), workerID, []string{"reports"}, 2); err != nil {
		t.Fatal(err)
	}
	if err := store.Heartbeat(t.Context(), secondWorker, []string{"email"}, 1); err != nil {
		t.Fatal(err)
	}

	get := func(path string) string {
		t.Helper()
		return request(t, server, "GET", path, "", "", localTestToken, 200).Body.String()
	}
	raw := get("/api/v1/jobs?queue=reports&type=report&status=succeeded&limit=1")
	jobs := decodePage[jobView](t, raw)
	if len(jobs.Items) != 1 || jobs.Items[0].ID != original.ID || jobs.NextCursor != nil ||
		strings.Contains(raw, `"payload"`) || strings.Contains(raw, `"result"`) {
		t.Fatalf("job summary response leaked content or contained wrong rows: %s", raw)
	}
	jobs = decodePage[jobView](t, get("/api/v1/jobs?limit=1"))
	if len(jobs.Items) != 1 || jobs.NextCursor == nil {
		t.Fatalf("first job page = %+v", jobs)
	}
	nextJobs := decodePage[jobView](t, get("/api/v1/jobs?limit=1&cursor="+url.QueryEscape(*jobs.NextCursor)))
	if len(nextJobs.Items) != 1 || nextJobs.Items[0].ID == jobs.Items[0].ID || nextJobs.NextCursor != nil {
		t.Fatalf("second job page = %+v", nextJobs)
	}

	attemptPath := "/api/v1/jobs/" + original.ID + "/attempts?limit=1"
	attempts := decodePage[attemptView](t, get(attemptPath))
	if len(attempts.Items) != 1 || attempts.Items[0].Outcome != queue.AttemptRetry || attempts.NextCursor == nil {
		t.Fatalf("first attempt page = %+v", attempts)
	}
	raw = get(attemptPath + "&cursor=" + *attempts.NextCursor)
	second := decodePage[attemptView](t, raw)
	if len(second.Items) != 1 || second.Items[0].Outcome != queue.AttemptSucceeded ||
		second.Items[0].Number != 2 || second.NextCursor != nil || strings.Contains(raw, job.Lease.Token) {
		t.Fatalf("unexpected second attempt page: %s", raw)
	}

	queues := decodePage[queueView](t, get("/api/v1/queues?limit=1"))
	if len(queues.Items) != 1 || queues.Items[0].Name != "email" || queues.Items[0].DuePending != 1 || queues.NextCursor == nil {
		t.Fatalf("first queue page = %+v", queues)
	}
	nextQueues := decodePage[queueView](t, get("/api/v1/queues?limit=1&cursor="+url.QueryEscape(*queues.NextCursor)))
	if len(nextQueues.Items) != 1 || nextQueues.Items[0].Name != "reports" || nextQueues.Items[0].Succeeded != 1 ||
		nextQueues.Items[0].OldestDueJobAgeSeconds != 0 || nextQueues.NextCursor != nil {
		t.Fatalf("second queue page = %+v", nextQueues)
	}

	workers := decodePage[workerView](t, get("/api/v1/workers?limit=1"))
	if len(workers.Items) != 1 || !workers.Items[0].Alive || workers.NextCursor == nil {
		t.Fatalf("first worker page = %+v", workers)
	}
	nextWorkers := decodePage[workerView](t, get("/api/v1/workers?limit=1&cursor="+url.QueryEscape(*workers.NextCursor)))
	if len(nextWorkers.Items) != 1 || nextWorkers.Items[0].ID == workers.Items[0].ID || nextWorkers.NextCursor != nil {
		t.Fatalf("second worker page = %+v", nextWorkers)
	}

	for _, path := range []string{
		"/api/v1/jobs?limit=101", "/api/v1/jobs?limit=1&limit=2", "/api/v1/jobs?status=wrong",
		"/api/v1/jobs?cursor=malformed", "/api/v1/queues?cursor=bad%2Fname", attemptPath + "&cursor=26",
	} {
		request(t, server, "GET", path, "", "", localTestToken, 400)
	}
	request(t, server, "GET", "/api/v1/jobs/00000000-0000-0000-0000-000000000000/attempts", "", "", localTestToken, 404)
}

func decodePage[T any](t *testing.T, document string) page[T] {
	t.Helper()
	var result page[T]
	if err := json.Unmarshal([]byte(document), &result); err != nil || result.Items == nil {
		t.Fatalf("invalid page %s, error=%v", document, err)
	}
	return result
}
