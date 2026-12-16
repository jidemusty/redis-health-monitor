package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

// freshWindow is how recent an instance's last success must be to count as fresh.
const freshWindow = 45 * time.Second

// Freshness value
const (
	freshnessFresh       = "fresh"
	freshnessStale       = "stale"
	freshnessUnavailable = "unavailable"
)

// instanceFreshness classifies how recent an instance's last successful check is.
//
//   - no success yet (nil)                 -> "unavailable"
//   - success at most freshWindow ago      -> "fresh" (exactly freshWindow counts)
//   - success more than freshWindow ago    -> "stale"
//
// It looks only at lastSuccessAt. Whether the latest attempt failed
// (last_error) is separate information and is deliberately not an input. A
// success time in the future, from clock skew, counts as fresh. now is a
// parameter so callers and tests control the clock.
func instanceFreshness(lastSuccessAt *time.Time, now time.Time) string {
	if lastSuccessAt == nil {
		return freshnessUnavailable
	}

	if now.Sub(*lastSuccessAt) <= freshWindow {
		return freshnessFresh
	}

	return freshnessStale
}

// redisAddrsFromEnv returns the configured Redis addresses from REDIS_ADDRS.
// It returns an error if the variable is unset or contains an invalid address.
func redisAddrsFromEnv() ([]string, error) {
	addrs, err := parseRedisAddrs(os.Getenv("REDIS_ADDRS"))
	if err != nil {
		return nil, fmt.Errorf("REDIS_ADDRS: %w", err)
	}

	return addrs, nil
}

// instancesHandler serves GET /api/instances. It lists the configured Redis
// addresses and nothing else: it does not contact Redis or PostgreSQL, so the
// list is configuration, not proof that the instance is reachable.
func instancesHandler(addrs []string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(addrs); err != nil {
			log.Printf("encode instances: %v", err)
		}
	}
}
