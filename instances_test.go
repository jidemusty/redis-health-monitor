package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestRedisAddrFromEnv(t *testing.T) {
	t.Run("returns the configured address", func(t *testing.T) {
		t.Setenv("REDIS_ADDR", "127.0.0.1:6399")
		got, err := redisAddrFromEnv()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "127.0.0.1:6399" {
			t.Errorf("addr = %q, want %q", got, "127.0.0.1:6399")
		}
	})

	t.Run("trims surrounding whitespace", func(t *testing.T) {
		t.Setenv("REDIS_ADDR", "  127.0.0.1:6399 \n")
		got, err := redisAddrFromEnv()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "127.0.0.1:6399" {
			t.Errorf("addr = %q, want %q", got, "127.0.0.1:6399")
		}
	})

	t.Run("unset is an error", func(t *testing.T) {
		t.Setenv("REDIS_ADDR", "") // registers restore of the original value
		os.Unsetenv("REDIS_ADDR")
		if got, err := redisAddrFromEnv(); err == nil {
			t.Fatalf("addr = %q, want an error", got)
		}
	})

	t.Run("empty is an error", func(t *testing.T) {
		t.Setenv("REDIS_ADDR", "")
		if got, err := redisAddrFromEnv(); err == nil {
			t.Fatalf("addr = %q, want an error", got)
		}
	})

	t.Run("blank is an error", func(t *testing.T) {
		t.Setenv("REDIS_ADDR", "   ")
		if got, err := redisAddrFromEnv(); err == nil {
			t.Fatalf("addr = %q, want an error", got)
		}
	})
}

func TestInstancesHandler_ReturnsAddrEvenIfRedisIsDown(t *testing.T) {
	const addr = "127.0.0.1:6399"

	// Make the premise explicit: nothing should be listening on this address.
	if conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
		conn.Close()
		t.Skipf("something is listening on %s; this test needs it unreachable", addr)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/instances", nil)
	rec := httptest.NewRecorder()

	instancesHandler(addr).ServeHTTP(rec, req)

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
	if len(got) != 1 || got[0] != addr {
		t.Errorf("body = %v, want [%q]", got, addr)
	}
}
