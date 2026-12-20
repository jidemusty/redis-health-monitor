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
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultListenAddr = "127.0.0.1:8080"

func listenAddrFromEnv() string {
	if addr := os.Getenv("LISTEN_ADDR"); addr != "" {
		return addr
	}
	return defaultListenAddr
}

// healthz is a liveness check: it only shows that this HTTP server is
// responding. It does not check Redis or PostgreSQL, so a 200 here does not
// mean those dependencies are healthy.
func healthz(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "ok")
}

// measurementsHandler serves GET /api/measurements?instance=&metric=&from=&to=.
func measurementsHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		instance, metric, from, to, err := parseHistoryQuery(r.URL.Query())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		// r.Context() is canceled if the client disconnects, which also cancels the query.
		measurements, err := queryMeasurements(r.Context(), pool, instance, metric, from, to)
		if err != nil {
			// Log the detail; don't leak database internals to the client.
			log.Printf("query measurements: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(measurements); err != nil {
			// The status line is already sent, so all we can do is log.
			log.Printf("encode measurements: %v", err)
		}
	}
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

// collectInterval is how often the background collector starts a new round.
const collectInterval = 15 * time.Second

// runService runs the HTTP server and the periodic collector together, and
// returns only after both have stopped.
//
// Both share one child context of ctx. When the server returns, for any reason
// (a stop signal, or failing to start at all), that context is canceled so the
// collector stops, and runService waits for the collector goroutine to finish.
// The caller can therefore close shared resources, such as the database pool,
// as soon as runService returns, knowing nothing is still using them.
//
// The result is the server's: nil after a normal shutdown, an error otherwise.
func runService(ctx context.Context, srv *http.Server, grace, interval time.Duration, collect func(context.Context) error) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		collectPeriodically(runCtx, interval, collect)
	}()

	err := runServer(runCtx, srv, grace)

	cancel()  // stop the collector and abort any check still running
	wg.Wait() // wait until it has really finished
	return err
}

// serve opens the database pool, then runs the HTTP server and the periodic
// collector until the server fails or the process is told to stop (Ctrl+C or
// SIGTERM), and returns any error.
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
	mux.HandleFunc("GET /api/instances", instancesHandler(pool, addrs))

	srv := &http.Server{
		Addr:              listenAddrFromEnv(),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// One long-lived client per instance, so connections are reused between rounds.
	// Deferred after pool.Close, so these close first, and both close only after
	// runService has returned, that is, after the collector has stopped.
	clients := newRedisClients(addrs)
	defer closeRedisClients(clients)

	// Each round checks every configured instance, at most two at a time.
	// The context passed in is canceled on shutdown, which aborts running checks.
	round := func(ctx context.Context) error {
		return collectRound(ctx, pool, clients, addrs)
	}

	// The deferred closes above run only after runService returns: after
	// in-flight requests finished (or the grace period ended) and after the
	// collector goroutine has stopped.
	return runService(ctx, srv, shutdownGrace, collectInterval, round)
}
