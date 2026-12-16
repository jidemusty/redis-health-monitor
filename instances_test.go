package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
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

func TestInstancesHandler_ReturnsAllAddrsEvenIfRedisIsDown(t *testing.T) {
	addrs := []string{"127.0.0.1:6399", "127.0.0.1:6398"}

	// Make the premise explicit: nothing should be listening on these addresses.
	for _, addr := range addrs {
		if conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
			conn.Close()
			t.Skipf("something is listening on %s; this test needs it unreachable", addr)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/instances", nil)
	rec := httptest.NewRecorder()

	instancesHandler(addrs).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want %q", ct, "application/json")
	}

	var got []string
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if !slices.Equal(got, addrs) {
		t.Errorf("body = %v, want %v", got, addrs)
	}
}

func TestInstanceFreshness(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	recent := now.Add(-44 * time.Second)
	atBoundary := now.Add(-45 * time.Second)
	stale := now.Add(-45*time.Second - time.Nanosecond)

	tests := []struct {
		name          string
		lastSuccessAt *time.Time
		want          string
	}{
		{
			name: "no successful collection",
			want: "unavailable",
		},
		{
			name:          "recent successful collection",
			lastSuccessAt: &recent,
			want:          "fresh",
		},
		{
			name:          "exactly at stale threshold",
			lastSuccessAt: &atBoundary,
			want:          "fresh",
		},
		{
			name:          "older than stale threshold",
			lastSuccessAt: &stale,
			want:          "stale",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := instanceFreshness(tt.lastSuccessAt, now); got != tt.want {
				t.Errorf("instanceFreshness(%v, %s) = %q, want %q",
					tt.lastSuccessAt, now, got, tt.want)
			}
		})
	}
}
