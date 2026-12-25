package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"taskforge/internal/queue"
)

func TestConfiguredReportSource(t *testing.T) {
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/report" {
			t.Error("worker did not use the configured GET endpoint")
		}
		if _, err := fmt.Fprint(w, `{"total":16}`); err != nil {
			t.Error(err)
		}
	}))
	defer fixture.Close()
	handler, err := reportSource(fixture.URL + "/report")
	if err != nil {
		t.Fatal(err)
	}
	result, err := handler(t.Context(), queue.Job{Payload: []byte(`{"url":"https://example.invalid"}`)})
	if err != nil || string(result) != `{"total":16}` {
		t.Fatalf("configured source returned %s, error=%v", result, err)
	}
	if _, err := reportSource("http://192.0.2.2/report"); err == nil {
		t.Fatal("report source accepted a non-loopback endpoint")
	}
}
