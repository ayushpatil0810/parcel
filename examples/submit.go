// Command examples submits a report job with a stable idempotency key.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./examples IDEMPOTENCY_KEY")
		os.Exit(2)
	}
	if err := submit(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func submit(key string) error {
	base := os.Getenv("TASKFORGE_URL")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	body, err := json.Marshal(struct {
		Type           string          `json:"type"`
		Payload        json.RawMessage `json:"payload"`
		IdempotencyKey string          `json:"idempotency_key"`
	}{"generate_report", json.RawMessage(`{"report_id":"sample","values":[3,5,8]}`), key})
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/jobs", bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid TaskForge URL")
	}
	req.Header.Set("Content-Type", "application/json")
	if token := os.Getenv("API_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return errors.New("submission failed. Check the connection and reuse the same idempotency key")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusConflict:
		return errors.New("idempotency key is already associated with different input")
	case http.StatusOK, http.StatusCreated:
		_, err := io.Copy(os.Stdout, io.LimitReader(response.Body, 256<<10))
		return err
	default:
		return fmt.Errorf("submission returned HTTP %d", response.StatusCode)
	}
}
