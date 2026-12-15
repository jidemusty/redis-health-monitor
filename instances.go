package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
)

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
