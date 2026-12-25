package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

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
	}
	decoder := json.NewDecoder(bytes.NewReader(job.Payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || strings.TrimSpace(input.ReportID) == "" ||
		len(input.ReportID) > 128 || len(input.Values) > 1000 {
		return nil, worker.Permanent(errors.New("invalid report input"))
	}
	var total int64
	for _, value := range input.Values {
		if value < -1_000_000_000_000 || value > 1_000_000_000_000 {
			return nil, worker.Permanent(errors.New("report value is out of range"))
		}
		total += value
	}
	return json.Marshal(struct {
		ReportID string `json:"report_id"`
		Count    int    `json:"count"`
		Total    int64  `json:"total"`
	}{input.ReportID, len(input.Values), total})
}
