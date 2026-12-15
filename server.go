package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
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

// shutdownGrace is how long in-flight requests get to finish after a stop signal.
const shutdownGrace = 5 * time.Second

// runServer starts srv and blocks until it fails or ctx is canceled. On
// cancellation it shuts the server down gracefully: it stops accepting new
// requests and waits up to grace for requests already in progress. A normal
// shutdown returns nil; any other failure is returned.
func runServer(ctx context.Context, srv *http.Server, grace time.Duration) error {
	// Buffered, so the goroutine can always deliver its result and exit, even
	// if nobody is left to receive it.
	srvErr := make(chan error, 1)
	go func() { srvErr <- srv.ListenAndServe() }()

	select {
	case err := <-srvErr:
		// The server stopped on its own, for example "address already in use".
		// ListenAndServe always returns a non-nil error.
		return err
	case <-ctx.Done():
	}

	// ctx is already canceled, so the shutdown deadline needs a fresh context.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		srv.Close() // grace period ran out: cut off whatever is still running
		return fmt.Errorf("graceful shutdown: %w", err)
	}

	// Shutdown makes ListenAndServe return http.ErrServerClosed, which is the
	// expected result here, not a failure.
	if err := <-srvErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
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

	// ctx is canceled when the process receives Ctrl+C or SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Once the first signal arrives, give signals their default behavior back,
	// so a second Ctrl+C during a slow shutdown ends the process immediately.
	context.AfterFunc(ctx, stop)

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return fmt.Errorf("open postgres pool: %w", err)
	}
	defer pool.Close()

	// pgxpool.New is lazy, so check the connection now and fail at startup.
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
	// pool.Close is deferred above, so it runs only after runServer returns,
	// that is, after in-flight requests have finished or the grace period ended.
	return runServer(ctx, srv, shutdownGrace)
}
