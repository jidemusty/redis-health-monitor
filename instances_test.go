package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRedisAddrsFromEnv(t *testing.T) {
	t.Run("single address", func(t *testing.T) {
		t.Setenv("REDIS_ADDRS", "127.0.0.1:6380")
		got, err := redisAddrsFromEnv()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := []string{"127.0.0.1:6380"}; !slices.Equal(got, want) {
			t.Errorf("addrs = %v, want %v", got, want)
		}
	})

	t.Run("list with whitespace", func(t *testing.T) {
		t.Setenv("REDIS_ADDRS", "127.0.0.1:6380, 127.0.0.1:6381 ,127.0.0.1:6382")
		got, err := redisAddrsFromEnv()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"127.0.0.1:6380", "127.0.0.1:6381", "127.0.0.1:6382"}
		if !slices.Equal(got, want) {
			t.Errorf("addrs = %v, want %v", got, want)
		}
	})

	t.Run("unset is an error", func(t *testing.T) {
		t.Setenv("REDIS_ADDRS", "") // registers restore of the original value
		os.Unsetenv("REDIS_ADDRS")
		got, err := redisAddrsFromEnv()
		if err == nil {
			t.Fatalf("addrs = %v, want an error", got)
		}
		if !strings.Contains(err.Error(), "REDIS_ADDRS") {
			t.Errorf("error = %q, want it to name REDIS_ADDRS", err)
		}
	})

	t.Run("blank is an error", func(t *testing.T) {
		t.Setenv("REDIS_ADDRS", "   ")
		if got, err := redisAddrsFromEnv(); err == nil {
			t.Fatalf("addrs = %v, want an error", got)
		}
	})

	t.Run("one invalid entry fails the whole list", func(t *testing.T) {
		t.Setenv("REDIS_ADDRS", "127.0.0.1:6380,nonsense")
		got, err := redisAddrsFromEnv()
		if err == nil {
			t.Fatalf("addrs = %v, want an error", got)
		}
		if got != nil {
			t.Errorf("addrs = %v alongside an error, want nil", got)
		}
	})
}

func TestInstancesHandler_ReturnsSavedAndMissingStatuses(t *testing.T) {
	ctx, pool, instance := newStatusTestInstance(t)
	failedAt := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	if err := recordInstanceStatus(ctx, pool, instance, failedAt, errors.New("connection refused")); err != nil {
		t.Fatalf("record status: %v", err)
	}
	missing := instance + "-missing"

	req := httptest.NewRequest(http.MethodGet, "/api/instances", nil)
	rec := httptest.NewRecorder()

	instancesHandler(pool, []string{missing, instance}).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want %q", ct, "application/json")
	}

	var got []InstanceStatus
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d statuses, want 2", len(got))
	}
	if want := (InstanceStatus{InstanceName: missing, Freshness: "unavailable"}); got[0] != want {
		t.Errorf("missing status = %+v, want %+v", got[0], want)
	}
	if failed := got[1]; failed.InstanceName != instance ||
		failed.LastAttemptAt == nil || !failed.LastAttemptAt.Equal(failedAt) ||
		failed.LastSuccessAt != nil || failed.LastError == nil || *failed.LastError != "connection refused" ||
		failed.Freshness != "unavailable" {
		t.Errorf("saved status = %+v, want recorded failure for %s with no success", failed, instance)
	}
}

func TestInstancesHandler_ReturnsGenericErrorWhenQueryFails(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://monitor@127.0.0.1:5433/redis_health?pool_min_conns=0")
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	pool.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/instances", nil)
	rec := httptest.NewRecorder()
	instancesHandler(pool, []string{"redis:6379"}).ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if got, want := rec.Body.String(), "internal server error\n"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestInstanceFreshness(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time {
		ts := now.Add(-d)
		return &ts
	}
	// The same instant as 40 seconds ago, written in another time zone.
	otherZone := now.Add(-40 * time.Second).In(time.FixedZone("IST", 5*3600+1800))

	tests := []struct {
		name string
		last *time.Time
		want string
	}{
		{"no success yet", nil, "unavailable"},
		{"just now", ago(0), "fresh"},
		{"10 seconds ago", ago(10 * time.Second), "fresh"},
		{"just under the window", ago(45*time.Second - time.Nanosecond), "fresh"},
		{"exactly 45 seconds ago", ago(45 * time.Second), "fresh"},
		{"just over the window", ago(45*time.Second + time.Nanosecond), "stale"},
		{"46 seconds ago", ago(46 * time.Second), "stale"},
		{"10 minutes ago", ago(10 * time.Minute), "stale"},
		{"a day ago", ago(24 * time.Hour), "stale"},
		{"slightly in the future (clock skew)", ago(-5 * time.Second), "fresh"},
		{"same instant in another time zone", &otherZone, "fresh"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := instanceFreshness(tt.last, now); got != tt.want {
				t.Errorf("instanceFreshness() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAssembleStatuses_FollowsConfigOrderAndFillsGaps(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	success := now.Add(-30 * time.Second)
	attempt := now.Add(-10 * time.Second)
	oldSuccess := now.Add(-5 * time.Minute)

	// The "database" returns rows for C and A only, in a different order than configured.
	found := map[string]InstanceStatus{
		"c:3": {InstanceName: "c:3", LastAttemptAt: &oldSuccess, LastSuccessAt: &oldSuccess},
		"a:1": {InstanceName: "a:1", LastAttemptAt: &attempt, LastSuccessAt: &success, LastError: ptrTo("connection refused")},
	}

	got := assembleStatuses([]string{"a:1", "b:2", "c:3"}, found, now)

	if len(got) != 3 {
		t.Fatalf("got %d statuses, want 3: %+v", len(got), got)
	}
	names := []string{got[0].InstanceName, got[1].InstanceName, got[2].InstanceName}
	if want := []string{"a:1", "b:2", "c:3"}; !slices.Equal(names, want) {
		t.Errorf("order = %v, want %v", names, want)
	}

	// A: has a row; the latest attempt failed, the earlier success is 30s old.
	if got[0].Freshness != "fresh" {
		t.Errorf("a freshness = %q, want fresh", got[0].Freshness)
	}
	if got[0].LastError == nil || *got[0].LastError != "connection refused" {
		t.Errorf("a lastError = %v, want connection refused", got[0].LastError)
	}

	// B: no row.
	if b := got[1]; b.LastAttemptAt != nil || b.LastSuccessAt != nil || b.LastError != nil || b.Freshness != "unavailable" {
		t.Errorf("b = %+v, want null fields and unavailable", b)
	}

	// C: has a row, last success 5 minutes ago.
	if got[2].Freshness != "stale" {
		t.Errorf("c freshness = %q, want stale", got[2].Freshness)
	}
}

func TestAssembleStatuses_NoAddressesIsEmptyNotNil(t *testing.T) {
	got := assembleStatuses(nil, nil, time.Now())
	if got == nil || len(got) != 0 {
		t.Errorf("assembleStatuses(nil) = %#v, want an empty non-nil slice", got)
	}
	b, err := json.Marshal(got)
	if err != nil || string(b) != "[]" {
		t.Errorf("JSON = %s (err %v), want []", b, err)
	}
}

func TestInstanceStatus_JSONUsesNullForMissingFields(t *testing.T) {
	b, err := json.Marshal(InstanceStatus{InstanceName: "b:2", Freshness: "unavailable"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"instanceName":"b:2","lastAttemptAt":null,"lastSuccessAt":null,"lastError":null,"freshness":"unavailable"}`
	if string(b) != want {
		t.Errorf("JSON = %s, want %s", b, want)
	}
}

func TestQueryInstanceStatuses(t *testing.T) {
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

	// Unique names, so this test never touches real or parallel data.
	prefix := fmt.Sprintf("test-inst-%d", time.Now().UnixNano())
	failing := prefix + "-failing"       // has a row: success, then a failed attempt
	missing := prefix + "-missing"       // configured but has no row
	stale := prefix + "-stale"           // has a row: only an old success
	unconfigured := prefix + "-unconfig" // has a row but is not in the config list
	all := []string{failing, missing, stale, unconfigured}

	// Registered before any insert, so rows are removed even if a step fails.
	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(),
			`DELETE FROM instance_status WHERE instance_name = ANY($1::text[])`, all)
		if err != nil {
			t.Errorf("cleanup test rows: %v", err)
		}
	})

	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	successAt := now.Add(-30 * time.Second)
	failedAt := now.Add(-10 * time.Second)
	staleAt := now.Add(-5 * time.Minute)

	record := func(instance string, at time.Time, cerr error) {
		t.Helper()
		if err := recordInstanceStatus(ctx, pool, instance, at, cerr); err != nil {
			t.Fatalf("record status for %s: %v", instance, err)
		}
	}
	record(failing, successAt, nil)
	record(failing, failedAt, errors.New("connection refused"))
	record(stale, staleAt, nil)
	record(unconfigured, successAt, nil)

	// Configured order is deliberately not the order the rows were inserted in.
	configured := []string{stale, missing, failing}

	got, err := queryInstanceStatuses(ctx, pool, configured, now)
	if err != nil {
		t.Fatalf("queryInstanceStatuses: %v", err)
	}

	// Exactly the configured instances, in configured order; the unconfigured row is not read.
	if len(got) != 3 {
		t.Fatalf("got %d statuses, want 3: %+v", len(got), got)
	}
	names := []string{got[0].InstanceName, got[1].InstanceName, got[2].InstanceName}
	if !slices.Equal(names, configured) {
		t.Errorf("order = %v, want %v", names, configured)
	}

	// stale: an old success and no error.
	if s := got[0]; s.Freshness != "stale" || s.LastError != nil ||
		s.LastSuccessAt == nil || !s.LastSuccessAt.Equal(staleAt) {
		t.Errorf("stale = %+v, want stale with success at %s and no error", s, staleAt)
	}

	// missing: no row, so null fields and unavailable.
	if m := got[1]; m.LastAttemptAt != nil || m.LastSuccessAt != nil || m.LastError != nil || m.Freshness != "unavailable" {
		t.Errorf("missing = %+v, want null fields and unavailable", m)
	}

	// failing: latest attempt failed, the earlier success is kept, error preserved.
	f := got[2]
	if f.LastAttemptAt == nil || !f.LastAttemptAt.Equal(failedAt) {
		t.Errorf("failing lastAttemptAt = %v, want %s", f.LastAttemptAt, failedAt)
	}
	if f.LastSuccessAt == nil || !f.LastSuccessAt.Equal(successAt) {
		t.Errorf("failing lastSuccessAt = %v, want %s", f.LastSuccessAt, successAt)
	}
	if f.LastError == nil || *f.LastError != "connection refused" {
		t.Errorf("failing lastError = %v, want connection refused", f.LastError)
	}
	if f.Freshness != "fresh" {
		t.Errorf("failing freshness = %q, want fresh (success was 30s ago; the error does not matter)", f.Freshness)
	}
}
