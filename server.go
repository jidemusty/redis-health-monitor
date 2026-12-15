package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const listenAddr = "127.0.0.1:8080"

func measurementsHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		instance, from, to, err := parseHistoryQuery(r.URL.Query())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		measurements, err := queryMeasurements(r.Context(), pool, instance, from, to)
		if err != nil {
			log.Printf("query measurements: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(measurements); err != nil {
			log.Printf("encode measurements: %v", err)
		}
	}
}

// healthz is a liveness check: it only shows that this HTTP server is
// responding. It does not check Redis or PostgreSQL, so a 200 here does not
// mean those dependencies are healthy.
func healthz(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "ok")
}

// serve runs the HTTP server until it fails, and returns that error.
func serve() error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is not set")
	}

	addrs, err := redisAddrsFromEnv()
	if err != nil {
		return err
	}

	ctx := context.Background()

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return fmt.Errorf("open postgres pool: %w", err)
	}

	defer pool.Close()

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := pool.Ping(pingCtx); err != nil {
		return fmt.Errorf("connect to postgres: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /api/measurements", measurementsHandler(pool))
	mux.HandleFunc("GET /api/instances", instancesHandler(addrs))

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	return srv.ListenAndServe()
}
