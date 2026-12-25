//go:build integration

package api

import (
	"encoding/json"
	"testing"
	"time"

	"taskforge/internal/queue"
)

func TestHTTPCancelAndReplay(t *testing.T) {
	server, store := integrationAPI(t)
	submit := func() jobDetail {
		t.Helper()
		response := request(t, server, "POST", "/api/v1/jobs", `{"type":"noop","payload":{}}`,
			"application/json", localTestToken, 201)
		var job jobDetail
		if err := json.Unmarshal(response.Body.Bytes(), &job); err != nil || job.ID == "" {
			t.Fatalf("unexpected submitted job: %s, error=%v", response.Body, err)
		}
		return job
	}
	pending := submit()
	path := "/api/v1/jobs/" + pending.ID
	request(t, server, "POST", path+"/cancel", "", "", localTestToken, 200)
	request(t, server, "POST", path+"/cancel", "", "", localTestToken, 200)
	request(t, server, "POST", path+"/retry", `{"idempotency_key":"wrong-state"}`, "application/json", localTestToken, 409)

	running := submit()
	path = "/api/v1/jobs/" + running.ID
	claimed, ok, err := store.Claim(t.Context(), []string{"default"}, "8e8203ef-01eb-46d5-b980-023a331e2178", time.Minute)
	if err != nil || !ok || claimed.ID != running.ID || claimed.Lease == nil {
		t.Fatalf("claim returned id=%s, claimed=%t, error=%v", claimed.ID, ok, err)
	}
	response := request(t, server, "POST", path+"/cancel", "", "", localTestToken, 202)
	var cancelResponse jobDetail
	if err := json.Unmarshal(response.Body.Bytes(), &cancelResponse); err != nil ||
		cancelResponse.Status != queue.Running || cancelResponse.CancelRequestedAt == nil {
		t.Fatalf("unexpected cancellation response: %s, error=%v", response.Body, err)
	}
	if _, err := store.Finish(t.Context(), running.ID, claimed.Lease.Owner, queue.Completion{}); err != nil {
		t.Fatal(err)
	}

	failed := submit()
	path = "/api/v1/jobs/" + failed.ID
	claimed, ok, err = store.Claim(t.Context(), []string{"default"}, "8e8203ef-01eb-46d5-b980-023a331e2178", time.Minute)
	if err != nil || !ok || claimed.ID != failed.ID || claimed.Lease == nil {
		t.Fatalf("claim for failure returned id=%s, claimed=%t, error=%v", claimed.ID, ok, err)
	}
	if _, err := store.Finish(t.Context(), failed.ID, claimed.Lease.Owner, queue.Completion{ErrorSummary: "fixture failure"}); err != nil {
		t.Fatal(err)
	}
	request(t, server, "POST", path+"/retry", `{}`, "application/json", localTestToken, 400)
	const replay = `{"idempotency_key":"replay-fixture"}`
	created := request(t, server, "POST", path+"/retry", replay, "application/json", localTestToken, 201)
	duplicate := request(t, server, "POST", path+"/retry", replay, "application/json", localTestToken, 200)
	var first, second jobDetail
	if err := json.Unmarshal(created.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(duplicate.Body.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	if first.ID == failed.ID || first.ID != second.ID || first.ReplayOf == nil || *first.ReplayOf != failed.ID ||
		first.Status != queue.Pending || first.Attempts != 0 || created.Header().Get("Location") != "/api/v1/jobs/"+first.ID {
		t.Fatalf("unexpected replay responses: %s | %s", created.Body, duplicate.Body)
	}
}
