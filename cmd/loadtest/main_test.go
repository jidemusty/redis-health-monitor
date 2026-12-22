package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunRequestsBoundsConcurrency(t *testing.T) {
	var active atomic.Int64
	var maxActive atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		current := active.Add(1)
		defer active.Add(-1)

		for {
			max := maxActive.Load()
			if current <= max || maxActive.CompareAndSwap(max, current) {
				break
			}
		}

		time.Sleep(10 * time.Millisecond)
		fmt.Fprint(w, "[]")
	}))
	defer server.Close()

	const requestCount = 40
	const workerCount = 4
	results, err := runRequests(server.Client(), server.URL, requestCount, workerCount)
	if err != nil {
		t.Fatalf("runRequests() error = %v", err)
	}
	if len(results) != requestCount {
		t.Fatalf("got %d results, want %d", len(results), requestCount)
	}
	if got := maxActive.Load(); got < 2 || got > workerCount {
		t.Errorf("maximum concurrent requests = %d, want between 2 and %d", got, workerCount)
	}
	for i, result := range results {
		if result.err != nil {
			t.Errorf("result %d error = %v", i, result.err)
		}
		if result.rows != 0 {
			t.Errorf("result %d rows = %d, want 0", i, result.rows)
		}
	}
}

func TestRunRequestsKeepsPartialFailures(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "temporary error", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, "[]")
	}))
	defer server.Close()

	results, err := runRequests(server.Client(), server.URL, 6, 2)
	if err != nil {
		t.Fatalf("runRequests() error = %v", err)
	}
	if len(results) != 6 {
		t.Fatalf("got %d results, want 6", len(results))
	}

	failures := 0
	for _, result := range results {
		if result.err != nil {
			failures++
		}
	}
	if failures != 1 {
		t.Errorf("got %d failed requests, want 1", failures)
	}
}

func TestLatencyPercentile(t *testing.T) {
	latencies := []time.Duration{
		40 * time.Millisecond,
		10 * time.Millisecond,
		30 * time.Millisecond,
		20 * time.Millisecond,
	}

	tests := []struct {
		percentile int
		want       time.Duration
	}{
		{percentile: 50, want: 20 * time.Millisecond},
		{percentile: 95, want: 40 * time.Millisecond},
		{percentile: 99, want: 40 * time.Millisecond},
	}

	for _, test := range tests {
		got, ok := latencyPercentile(latencies, test.percentile)
		if !ok {
			t.Fatalf("latencyPercentile(..., %d) returned no result", test.percentile)
		}
		if got != test.want {
			t.Errorf("latencyPercentile(..., %d) = %s, want %s", test.percentile, got, test.want)
		}
	}

	if latencies[0] != 40*time.Millisecond {
		t.Errorf("latencyPercentile modified input; first latency = %s", latencies[0])
	}
}

func TestLatencyPercentileRejectsEmptyAndInvalidPercentiles(t *testing.T) {
	if _, ok := latencyPercentile(nil, 50); ok {
		t.Error("latencyPercentile(nil, 50) returned a result")
	}

	latencies := []time.Duration{time.Millisecond}
	for _, percentile := range []int{0, -1, 101} {
		if _, ok := latencyPercentile(latencies, percentile); ok {
			t.Errorf("latencyPercentile(..., %d) returned a result", percentile)
		}
	}
}
