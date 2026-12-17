package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// statusRow is one stored instance_status row.
type statusRow struct {
	lastAttemptAt time.Time
	lastSuccessAt *time.Time
	lastError     *string
}

func ptrTo[T any](v T) *T { return &v }

// newStatusTestInstance opens a pool and returns a unique instance name whose
// instance_status row is deleted when the test ends. It skips the test if
// DATABASE_URL is not set.
func newStatusTestInstance(t *testing.T) (context.Context, *pgxpool.Pool, string) {
	t.Helper()

	ctx, pool := newStatusTestPool(t)

	// Unique name so this test never touches real or parallel data.
	instance := fmt.Sprintf("test-status-%d", time.Now().UnixNano())
	cleanupStatusTestInstance(t, pool, instance)

	return ctx, pool, instance
}

func newStatusTestPool(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()

	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres integration test")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close) // registered first, so it runs last

	return ctx, pool
}

func cleanupStatusTestInstance(t *testing.T, pool *pgxpool.Pool, instance string) {
	t.Helper()

	// Registered before any insert, so rows are removed even if a step fails.
	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(),
			`DELETE FROM measurements WHERE instance_name = $1`, instance)
		if err != nil {
			t.Errorf("cleanup test measurements: %v", err)
		}

		_, err = pool.Exec(context.Background(),
			`DELETE FROM instance_status WHERE instance_name = $1`, instance)
		if err != nil {
			t.Errorf("cleanup test row: %v", err)
		}
	})
}

func readStatus(t *testing.T, ctx context.Context, pool *pgxpool.Pool, instance string) statusRow {
	t.Helper()
	var r statusRow
	err := pool.QueryRow(ctx,
		`SELECT last_attempt_at, last_success_at, last_error
		 FROM instance_status WHERE instance_name = $1`, instance,
	).Scan(&r.lastAttemptAt, &r.lastSuccessAt, &r.lastError)
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	return r
}

func assertStatus(t *testing.T, step string, got statusRow, attempt time.Time, success *time.Time, errMsg *string) {
	t.Helper()

	if !got.lastAttemptAt.Equal(attempt) {
		t.Errorf("%s: last_attempt_at = %s, want %s", step, got.lastAttemptAt, attempt)
	}

	switch {
	case success == nil && got.lastSuccessAt != nil:
		t.Errorf("%s: last_success_at = %s, want NULL", step, got.lastSuccessAt)
	case success != nil && got.lastSuccessAt == nil:
		t.Errorf("%s: last_success_at = NULL, want %s", step, success)
	case success != nil && !got.lastSuccessAt.Equal(*success):
		t.Errorf("%s: last_success_at = %s, want %s", step, got.lastSuccessAt, success)
	}

	switch {
	case errMsg == nil && got.lastError != nil:
		t.Errorf("%s: last_error = %q, want NULL", step, *got.lastError)
	case errMsg != nil && got.lastError == nil:
		t.Errorf("%s: last_error = NULL, want %q", step, *errMsg)
	case errMsg != nil && *got.lastError != *errMsg:
		t.Errorf("%s: last_error = %q, want %q", step, *got.lastError, *errMsg)
	}
}

func countStatusRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, instance string) int {
	t.Helper()
	var n int
	err := pool.QueryRow(ctx,
		`SELECT count(*) FROM instance_status WHERE instance_name = $1`, instance).Scan(&n)
	if err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

func TestRecordInstanceStatus_SuccessFailureRecovery(t *testing.T) {
	ctx, pool, instance := newStatusTestInstance(t)

	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	t1 := base                      // 10:00 success
	t2 := base.Add(1 * time.Minute) // 10:01 failure
	t3 := base.Add(2 * time.Minute) // 10:02 failure again, different message
	t4 := base.Add(3 * time.Minute) // 10:03 recovery

	// 1. First attempt succeeds: the row is created.
	if err := recordInstanceStatus(ctx, pool, instance, t1, nil); err != nil {
		t.Fatalf("record success: %v", err)
	}
	assertStatus(t, "after success", readStatus(t, ctx, pool, instance), t1, &t1, nil)

	// 2. The next attempt fails: attempt time and error change, last success stays at 10:00.
	if err := recordInstanceStatus(ctx, pool, instance, t2, errors.New("connection refused")); err != nil {
		t.Fatalf("record failure: %v", err)
	}
	assertStatus(t, "after failure", readStatus(t, ctx, pool, instance), t2, &t1, ptrTo("connection refused"))

	// 3. A second failure replaces the error text and still keeps the 10:00 success.
	if err := recordInstanceStatus(ctx, pool, instance, t3, errors.New("i/o timeout")); err != nil {
		t.Fatalf("record second failure: %v", err)
	}
	assertStatus(t, "after second failure", readStatus(t, ctx, pool, instance), t3, &t1, ptrTo("i/o timeout"))

	// 4. Recovery: success time moves forward and the error is cleared.
	if err := recordInstanceStatus(ctx, pool, instance, t4, nil); err != nil {
		t.Fatalf("record recovery: %v", err)
	}
	assertStatus(t, "after recovery", readStatus(t, ctx, pool, instance), t4, &t4, nil)

	// All four attempts updated a single row.
	if n := countStatusRows(t, ctx, pool, instance); n != 1 {
		t.Errorf("rows for %s = %d, want 1", instance, n)
	}
}

func TestRecordInstanceStatus_FirstAttemptFailsLeavesSuccessNull(t *testing.T) {
	ctx, pool, instance := newStatusTestInstance(t)

	t1 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)

	// An instance that has never worked: there is no success time to keep.
	if err := recordInstanceStatus(ctx, pool, instance, t1, errors.New("connection refused")); err != nil {
		t.Fatalf("record first failure: %v", err)
	}
	assertStatus(t, "after first failure", readStatus(t, ctx, pool, instance), t1, nil, ptrTo("connection refused"))

	// Its first success then fills in last_success_at.
	if err := recordInstanceStatus(ctx, pool, instance, t2, nil); err != nil {
		t.Fatalf("record first success: %v", err)
	}
	assertStatus(t, "after first success", readStatus(t, ctx, pool, instance), t2, &t2, nil)
}

func TestCollectOne_RecordsRedisFailure(t *testing.T) {
	ctx, pool := newStatusTestPool(t)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for an unused Redis address: %v", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("close unused Redis address: %v", err)
	}
	cleanupStatusTestInstance(t, pool, addr)
	clients := newRedisClients([]string{addr})
	t.Cleanup(func() { closeRedisClients(clients) })

	startedAt := time.Now().UTC()
	err = collectOne(ctx, pool, clients[addr], addr)
	if err == nil {
		t.Fatal("collectOne returned nil for an unreachable Redis instance")
	}

	got := readStatus(t, ctx, pool, addr)
	if got.lastAttemptAt.Before(startedAt) || got.lastAttemptAt.After(time.Now().UTC()) {
		t.Errorf("last_attempt_at = %s, want a time during the collection attempt", got.lastAttemptAt)
	}
	if got.lastSuccessAt != nil {
		t.Errorf("last_success_at = %s, want NULL", got.lastSuccessAt)
	}
	if got.lastError == nil || *got.lastError == "" {
		t.Errorf("last_error = %v, want the Redis failure", got.lastError)
	}

	var measurementCount int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM measurements WHERE instance_name = $1`, addr,
	).Scan(&measurementCount); err != nil {
		t.Fatalf("count measurements: %v", err)
	}
	if measurementCount != 0 {
		t.Errorf("measurements = %d, want 0 after a Redis failure", measurementCount)
	}
}

func TestCollectOne_RecordsStalledRedisFailure(t *testing.T) {
	ctx, pool := newStatusTestPool(t)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for fake Redis: %v", err)
	}
	addr := listener.Addr().String()
	cleanupStatusTestInstance(t, pool, addr)

	accepted := make(chan struct{})
	releaseServer := make(chan struct{})
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		close(accepted)
		<-releaseServer
	}()
	t.Cleanup(func() {
		close(releaseServer)
		if err := listener.Close(); err != nil {
			t.Errorf("close fake Redis listener: %v", err)
		}
		select {
		case <-serverDone:
		case <-time.After(time.Second):
			t.Error("fake Redis server goroutine did not stop")
		}
	})

	clients := newRedisClients([]string{addr})
	t.Cleanup(func() { closeRedisClients(clients) })

	// Bound the test itself in case the client stops honoring checkTimeout.
	ctx, cancel := context.WithTimeout(ctx, checkTimeout+5*time.Second)
	defer cancel()

	startedAt := time.Now()
	err = collectOne(ctx, pool, clients[addr], addr)
	elapsed := time.Since(startedAt)
	if err == nil {
		t.Fatal("collectOne returned nil for a stalled Redis instance")
	}
	if elapsed < checkTimeout-500*time.Millisecond {
		t.Errorf("collectOne returned after %s, want it to reach the %s check deadline", elapsed, checkTimeout)
	}
	if elapsed > checkTimeout+statusTimeout+2*time.Second {
		t.Errorf("collectOne took %s, want it bounded near the %s check deadline", elapsed, checkTimeout)
	}
	select {
	case <-accepted:
	default:
		t.Fatal("fake Redis server did not accept the connection")
	}

	got := readStatus(t, ctx, pool, addr)
	if got.lastAttemptAt.Before(startedAt) || got.lastAttemptAt.After(time.Now().UTC()) {
		t.Errorf("last_attempt_at = %s, want a time during the collection attempt", got.lastAttemptAt)
	}
	if got.lastSuccessAt != nil {
		t.Errorf("last_success_at = %s, want NULL", got.lastSuccessAt)
	}
	if got.lastError == nil || *got.lastError == "" {
		t.Errorf("last_error = %v, want the Redis timeout", got.lastError)
	}

	var measurementCount int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM measurements WHERE instance_name = $1`, addr,
	).Scan(&measurementCount); err != nil {
		t.Fatalf("count measurements: %v", err)
	}
	if measurementCount != 0 {
		t.Errorf("measurements = %d, want 0 after a Redis timeout", measurementCount)
	}
}
