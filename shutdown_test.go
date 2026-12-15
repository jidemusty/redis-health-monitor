package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// freeAddr returns a loopback address that was free a moment ago.
func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find free port: %v", err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

func waitForHandler(t *testing.T, inHandler <-chan struct{}) {
	t.Helper()
	select {
	case <-inHandler:
	case <-time.After(2 * time.Second):
		t.Fatal("request did not reach handler")
	}
}

// startTestServer runs runServer and waits until the server accepts connections.
func startTestServer(t *testing.T, ctx context.Context, handler http.Handler, grace time.Duration) (addr string, result <-chan error) {
	t.Helper()
	addr = freeAddr(t)
	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}

	res := make(chan error, 1)
	go func() { res <- runServer(ctx, srv, grace) }()

	deadline := time.Now().Add(2 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if err == nil {
			conn.Close()
			return addr, res
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never started listening on %s", addr)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunServer_InFlightRequestFinishesBeforeShutdownReturns(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	inHandler := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, r *http.Request) {
		close(inHandler)
		time.Sleep(300 * time.Millisecond)
		fmt.Fprint(w, "finished")
	})

	addr, result := startTestServer(t, ctx, mux, 5*time.Second)

	type reply struct {
		body string
		err  error
	}
	replies := make(chan reply, 1)
	go func() {
		resp, err := http.Get("http://" + addr + "/slow")
		if err != nil {
			replies <- reply{err: err}
			return
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		replies <- reply{body: string(b), err: err}
	}()

	waitForHandler(t, inHandler) // the request is now in progress
	stop()      // the "Ctrl+C"

	select {
	case err := <-result:
		if err != nil {
			t.Errorf("runServer() = %v, want nil after a graceful shutdown", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runServer did not return")
	}

	r := <-replies
	if r.err != nil || r.body != "finished" {
		t.Errorf("in-flight request got (%q, %v), want (\"finished\", nil)", r.body, r.err)
	}

	// New connections are refused after shutdown.
	if conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
		conn.Close()
		t.Error("server still accepts connections after shutdown")
	}
}

func TestRunServer_ShutdownTimeoutReturnsError(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	inHandler := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stuck", func(w http.ResponseWriter, r *http.Request) {
		close(inHandler)
		time.Sleep(2 * time.Second) // outlasts the grace period
	})

	addr, result := startTestServer(t, ctx, mux, 100*time.Millisecond)

	go func() {
		if resp, err := http.Get("http://" + addr + "/stuck"); err == nil {
			resp.Body.Close()
		}
	}()
	waitForHandler(t, inHandler)
	stop()

	start := time.Now()
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("runServer() = %v, want an error wrapping context.DeadlineExceeded", err)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("returned after %s, want about the 100ms grace period", took)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runServer did not return after the grace period")
	}
}

func TestRunServer_ReturnsListenError(t *testing.T) {
	// Occupy a port, then ask runServer to listen on the same one.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	srv := &http.Server{Addr: l.Addr().String(), Handler: http.NewServeMux()}

	res := make(chan error, 1)
	go func() { res <- runServer(context.Background(), srv, time.Second) }()

	select {
	case err := <-res:
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			t.Errorf("runServer() = %v, want an address-in-use error", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runServer did not return for a port that is already in use")
	}
}

func TestRunServer_CancelWithNoRequestsReturnsNil(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	_, result := startTestServer(t, ctx, http.NewServeMux(), time.Second)

	stop()
	select {
	case err := <-result:
		if err != nil {
			t.Errorf("runServer() = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runServer did not return")
	}
}
