package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"taskforge/internal/queue"
	"taskforge/internal/worker"
)

func generateReport(ctx context.Context, job queue.Job) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var input struct {
		ReportID string  `json:"report_id"`
		Values   []int64 `json:"values"`
		DelayMS  int     `json:"delay_ms"`
	}
	decoder := json.NewDecoder(bytes.NewReader(job.Payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || strings.TrimSpace(input.ReportID) == "" ||
		len(input.ReportID) > 128 || len(input.Values) > 1000 || input.DelayMS < 0 || input.DelayMS > 10000 {
		return nil, worker.Permanent(errors.New("invalid report input"))
	}
	var total int64
	for _, value := range input.Values {
		if value < -1_000_000_000_000 || value > 1_000_000_000_000 {
			return nil, worker.Permanent(errors.New("report value is out of range"))
		}
		total += value
	}
	if input.DelayMS > 0 {
		timer := time.NewTimer(time.Duration(input.DelayMS) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return json.Marshal(struct {
		ReportID string `json:"report_id"`
		Count    int    `json:"count"`
		Total    int64  `json:"total"`
	}{input.ReportID, len(input.Values), total})
}
