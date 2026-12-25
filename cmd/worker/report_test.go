package main

import (
	"testing"

	"taskforge/internal/queue"
)

func TestGenerateReport(t *testing.T) {
	data, err := generateReport(t.Context(), queue.Job{Payload: []byte(`{"report_id":"sample","values":[3,5,8]}`)})
	if err != nil || string(data) != `{"report_id":"sample","count":3,"total":16}` {
		t.Fatalf("report = %s, error=%v", data, err)
	}
	if _, err := generateReport(t.Context(), queue.Job{Payload: []byte(`{"report_id":"sample","values":[1000000000001]}`)}); err == nil {
		t.Fatal("out-of-range report value was accepted")
	}
	if _, err := generateReport(t.Context(), queue.Job{Payload: []byte(`{"report_id":"sample","delay_ms":10001}`)}); err == nil {
		t.Fatal("out-of-range report delay was accepted")
	}
}
