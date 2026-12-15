package main

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestQueryMeasurements_HalfOpenRange(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres integration test")
	}

	ctx := context.Background()

	pool, err := pgxpool.New(ctx, url)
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
		at   time.Time
		used int64
	}{
		{base, 100},                      // 10:00
		{base.Add(1 * time.Minute), 200}, // 10:01
		{base.Add(2 * time.Minute), 300}, // 10:02
	}
	for _, r := range readings {
		_, err := pool.Exec(ctx,
			`INSERT INTO measurements (instance_name, collected_at, used_memory_bytes)
			 VALUES ($1, $2, $3)`,
			instance, r.at, r.used)
		if err != nil {
			t.Fatalf("insert reading at %s: %v", r.at.Format(time.RFC3339), err)
		}
	}

	// Half-open range [10:01, 10:02).
	from := base.Add(1 * time.Minute)
	to := base.Add(2 * time.Minute)

	got, err := queryMeasurements(ctx, pool, instance, from, to)
	if err != nil {
		t.Fatalf("queryMeasurements: %v", err)
	}

	if len(got) != 1 {
		t.Fatalf("got %d measurements, want 1: %+v", len(got), got)
	}
	if got[0].InstanceName != instance {
		t.Errorf("InstanceName = %q, want %q", got[0].InstanceName, instance)
	}
	if !got[0].CollectedAt.Equal(from) {
		t.Errorf("CollectedAt = %s, want %s", got[0].CollectedAt, from)
	}
	if got[0].UsedMemoryBytes != 200 {
		t.Errorf("UsedMemoryBytes = %d, want 200", got[0].UsedMemoryBytes)
	}
}
