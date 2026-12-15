package main

import (
	"fmt"
	"net/http"
	"time"
)

const listenAddr = "127.0.0.1:8080"

// healthz is a liveness check: it only shows that this HTTP server is
// responding. It does not check Redis or PostgreSQL, so a 200 here does not
// mean those dependencies are healthy.
func healthz(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "ok")
}

// serve runs the HTTP server until it fails, and returns that error.
func serve() error {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	return srv.ListenAndServe()
}
