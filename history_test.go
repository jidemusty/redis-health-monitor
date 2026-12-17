package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMeasurementsHandler_MetricAndHalfOpenRange(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres integration test")
	}

	ctx := context.Background()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)

	// Unique instance name so this test never touches real or parallel data.
	instance := fmt.Sprintf("test-%d", time.Now().UnixNano())

	// Registered before the inserts, so rows are removed even if an insert fails midway.
	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(),
			`DELETE FROM measurements WHERE instance_name = $1`, instance)
		if err != nil {
			t.Errorf("cleanup test rows: %v", err)
		}
	})

	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	readings := []struct {
		at     time.Time
		metric string
		value  int64
	}{
		{base, usedMemoryMetric, 100},
		{base.Add(time.Minute), usedMemoryMetric, 200},
		{base.Add(time.Minute), "connected_clients", 3},
		{base.Add(2 * time.Minute), usedMemoryMetric, 300},
	}
	for _, r := range readings {
		_, err := pool.Exec(ctx,
			`INSERT INTO measurements (instance_name, collected_at, metric_name, value)
			 VALUES ($1, $2, $3, $4)`,
			instance, r.at, r.metric, r.value)
		if err != nil {
			t.Fatalf("insert reading at %s: %v", r.at.Format(time.RFC3339), err)
		}
	}

	// Half-open range [10:01, 10:02).
	from := base.Add(1 * time.Minute)
	to := base.Add(2 * time.Minute)

	params := url.Values{
		"instance": {instance},
		"from":     {from.Format(time.RFC3339)},
		"to":       {to.Format(time.RFC3339)},
	}
	defaultQuery := params.Encode()
	params.Set("metric", "connected_clients")
	handler := measurementsHandler(pool)
	for _, tt := range []struct {
		name  string
		query string
		want  string
	}{
		{"explicit metric", params.Encode(), fmt.Sprintf(
			`[{"instanceName":%q,"collectedAt":"2026-12-15T10:01:00Z","metricName":"connected_clients","value":3}]`, instance)},
		{"default metric", defaultQuery, fmt.Sprintf(
			`[{"instanceName":%q,"collectedAt":"2026-12-15T10:01:00Z","metricName":"used_memory_bytes","value":200}]`, instance)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/measurements?"+tt.query, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body)
			}
			var got, want []map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if err := json.Unmarshal([]byte(tt.want), &want); err != nil {
				t.Fatalf("decode expected response: %v", err)
			}
			if len(got) != 1 || !maps.Equal(got[0], want[0]) {
				t.Errorf("response = %s, want %s", rec.Body, tt.want)
			}
		})
	}
}
