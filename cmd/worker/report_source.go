package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	"taskforge/internal/queue"
	"taskforge/internal/worker"
)

func reportSource(rawURL string) (worker.Handler, error) {
	target, err := url.Parse(rawURL)
	if err != nil || target.Scheme != "http" || target.User != nil {
		return nil, errors.New("REPORT_SOURCE_URL must be a loopback HTTP URL")
	}
	ip, err := netip.ParseAddr(target.Hostname())
	if err != nil || !ip.Unmap().IsLoopback() {
		return nil, errors.New("REPORT_SOURCE_URL must use a loopback IP")
	}
	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			MaxIdleConnsPerHost: 32,
			MaxConnsPerHost:     32,
			IdleConnTimeout:     30 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return func(ctx context.Context, _ queue.Job) (json.RawMessage, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if err != nil {
			return nil, err
		}
		response, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("configured report source returned HTTP %d", response.StatusCode)
		}
		const maxReportBytes = 4 << 10
		data, err := io.ReadAll(io.LimitReader(response.Body, maxReportBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxReportBytes || !json.Valid(data) {
			return nil, errors.New("configured report source returned an invalid result")
		}
		return json.RawMessage(data), nil
	}, nil
}
