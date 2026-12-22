package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"sync"
	"time"
)

const (
	loadRequestCount = 100
	loadWorkerCount  = 5
)

type requestResult struct {
	elapsed time.Duration
	rows    int
	err     error
}

func latencyPercentile(latencies []time.Duration, percentile int) (time.Duration, bool) {
	if len(latencies) == 0 || percentile < 1 || percentile > 100 {
		return 0, false
	}

	sorted := append([]time.Duration(nil), latencies...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i] < sorted[j]
	})

	rank := (percentile*len(sorted) + 99) / 100
	return sorted[rank-1], true
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	now := time.Now().UTC()
	u := url.URL{
		Scheme: "http",
		Host:   "monitor:8080",
		Path:   "/api/measurements",
	}

	query := u.Query()
	query.Set("instance", "redis1:6379")
	query.Set("metric", "used_memory_bytes")
	query.Set("from", now.Add(-time.Hour).Format(time.RFC3339))
	query.Set("to", now.Format(time.RFC3339))
	u.RawQuery = query.Encode()

	client := &http.Client{Timeout: 5 * time.Second}
	startedAt := time.Now()
	results, err := runRequests(client, u.String(), loadRequestCount, loadWorkerCount)
	if err != nil {
		return err
	}
	elapsed := time.Since(startedAt)

	failures := 0
	latencies := make([]time.Duration, 0, len(results))
	for i, result := range results {
		if result.err != nil {
			failures++
			fmt.Printf("request=%d failed elapsed=%s error=%v\n", i+1, result.elapsed, result.err)
			continue
		}

		latencies = append(latencies, result.elapsed)
	}

	errorRate := 0.0
	attemptsPerSecond := 0.0
	if len(results) > 0 {
		errorRate = float64(failures) / float64(len(results)) * 100
	}
	if elapsed > 0 {
		attemptsPerSecond = float64(len(results)) / elapsed.Seconds()
	}

	formatPercentile := func(percentile int) string {
		latency, ok := latencyPercentile(latencies, percentile)
		if !ok {
			return "n/a"
		}
		return latency.String()
	}

	fmt.Printf(
		"requests=%d workers=%d failures=%d error_rate=%.1f%% elapsed=%s attempts_per_second=%.1f successful_latency_p50=%s successful_latency_p95=%s successful_latency_p99=%s\n",
		len(results), loadWorkerCount, failures, errorRate, elapsed, attemptsPerSecond,
		formatPercentile(50), formatPercentile(95), formatPercentile(99),
	)
	if failures > 0 {
		return fmt.Errorf("%d of %d requests failed", failures, len(results))
	}
	return nil
}

func runRequests(client *http.Client, endpoint string, requestCount, workerCount int) ([]requestResult, error) {
	if requestCount < 0 {
		return nil, fmt.Errorf("request count cannot be negative: %d", requestCount)
	}
	if workerCount < 1 {
		return nil, fmt.Errorf("worker count must be positive: %d", workerCount)
	}

	results := make([]requestResult, requestCount)
	jobs := make(chan int)
	var workers sync.WaitGroup

	workers.Add(workerCount)
	for range workerCount {
		go func() {
			defer workers.Done()
			for index := range jobs {
				results[index] = requestOnce(client, endpoint)
			}
		}()
	}

	for index := range requestCount {
		jobs <- index
	}
	close(jobs)
	workers.Wait()

	return results, nil
}

func requestOnce(client *http.Client, endpoint string) (result requestResult) {
	start := time.Now()
	defer func() {
		result.elapsed = time.Since(start)
	}()

	resp, err := client.Get(endpoint)
	if err != nil {
		result.err = fmt.Errorf("request failed: %w", err)
		return result
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		result.err = fmt.Errorf("unexpected HTTP status: %s", resp.Status)
		return result
	}

	var measurements []json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&measurements); err != nil {
		result.err = fmt.Errorf("decode response: %w", err)
		return result
	}

	result.rows = len(measurements)
	return result
}
