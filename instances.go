package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
)

// redisAddrFromEnv returns the configured Redis address from REDIS_ADDR.
// It returns an error if the variable is unset or blank.
func redisAddrFromEnv() (string, error) {
	addr := strings.TrimSpace(os.Getenv("REDIS_ADDR"))
	if addr == "" {
		return "", errors.New("REDIS_ADDR is not set or is blank")
	}

	return addr, nil
}

// instancesHandler serves GET /api/instances. It lists the configured Redis
// address and nothing else: it does not contact Redis or PostgreSQL, so the
// list is configuration, not proof that the instance is reachable.
func instancesHandler(addr string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode([]string{addr}); err != nil {
			log.Printf("encode instances: %v", err)
		}
	}
}
