package queue

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNormalizeSubmission(t *testing.T) {
	priority := 0
	runAt := time.Date(2027, 1, 2, 3, 4, 5, 1234, time.FixedZone("offset", 2*60*60))
	got, err := (Submission{
		Type: "report", Payload: []byte(`{ "z": 9007199254740993, "a": {"b": true, "a": false}}`),
		Priority: &priority, RunAt: &runAt,
	}).Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if got.Queue != DefaultQueue || got.Priority != 0 || got.MaxAttempts != 3 || got.TimeoutSeconds != 60 {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	if got.RunAt == nil || *got.RunAt != time.Date(2027, 1, 2, 1, 4, 5, 1000, time.UTC) {
		t.Fatalf("unexpected normalized scheduled time: %v", got.RunAt)
	}
	const wantPayload = `{"a":{"a":false,"b":true},"z":9007199254740993}`
	if string(got.Payload) != wantPayload {
		t.Fatalf("payload = %s, want %s", got.Payload, wantPayload)
	}
}

func TestNormalizeRejectsInvalidSubmission(t *testing.T) {
	zero := 0
	emptyKey := ""
	negativePriority := -1
	for _, tt := range []struct {
		name  string
		input Submission
	}{
		{"missing type", Submission{Payload: []byte(`{}`)}},
		{"bad queue", Submission{Queue: "bad/name", Type: "report", Payload: []byte(`{}`)}},
		{"null payload", Submission{Type: "report", Payload: []byte(`null`)}},
		{"trailing object", Submission{Type: "report", Payload: []byte(`{} {}`)}},
		{"oversized payload", Submission{Type: "report", Payload: []byte(`{"x":"` + strings.Repeat("x", MaxPayloadBytes) + `"}`)}},
		{"negative priority", Submission{Type: "report", Payload: []byte(`{}`), Priority: &negativePriority}},
		{"zero attempts", Submission{Type: "report", Payload: []byte(`{}`), MaxAttempts: &zero}},
		{"zero timeout", Submission{Type: "report", Payload: []byte(`{}`), TimeoutSeconds: &zero}},
		{"empty key", Submission{Type: "report", Payload: []byte(`{}`), IdempotencyKey: &emptyKey}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.input.Normalize(); !errors.Is(err, ErrInvalid) {
				t.Fatalf("expected invalid submission, got %v", err)
			}
		})
	}
}
