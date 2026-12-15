package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCollectAll_EveryAddressCheckedOnce(t *testing.T) {
	addrs := []string{"a:1", "b:2", "c:3", "d:4", "e:5", "f:6", "g:7"}

	var mu sync.Mutex
	counts := make(map[string]int)

	err := collectAll(addrs, func(addr string) error {
		mu.Lock()
		counts[addr]++
		mu.Unlock()
		return nil
	})
	if err != nil {
		t.Fatalf("collectAll() = %v, want nil", err)
	}

	for _, addr := range addrs {
		if counts[addr] != 1 {
			t.Errorf("%s checked %d times, want 1", addr, counts[addr])
		}
	}
	if len(counts) != len(addrs) {
		t.Errorf("checked %d distinct addresses, want %d", len(counts), len(addrs))
	}
}

func TestCollectAll_FailuresDoNotStopOtherChecks(t *testing.T) {
	addrs := []string{"a:1", "b:2", "c:3", "d:4", "e:5"}
	errDown := errors.New("connection refused")

	var mu sync.Mutex
	var called []string

	err := collectAll(addrs, func(addr string) error {
		mu.Lock()
		called = append(called, addr)
		mu.Unlock()
		if addr == "b:2" || addr == "d:4" {
			return errDown
		}
		return nil
	})

	// Every address was tried, whatever order the workers took them in.
	slices.Sort(called)
	if !slices.Equal(called, addrs) {
		t.Errorf("called = %v, want %v", called, addrs)
	}

	if err == nil {
		t.Fatal("collectAll() = nil, want an error")
	}
	msg := err.Error()
	for _, addr := range []string{"b:2", "d:4"} {
		if !strings.Contains(msg, addr) {
			t.Errorf("error = %q, want it to name %s", msg, addr)
		}
	}
	for _, addr := range []string{"a:1", "c:3", "e:5"} {
		if strings.Contains(msg, addr) {
			t.Errorf("error = %q, should not name %s, which succeeded", msg, addr)
		}
	}
	if !errors.Is(err, errDown) {
		t.Error("errors.Is(err, errDown) = false, want the original error preserved")
	}
	// Failures are reported in address order, not completion order.
	if strings.Index(msg, "b:2") > strings.Index(msg, "d:4") {
		t.Errorf("error = %q, want b:2 before d:4", msg)
	}
}

func TestCollectAll_AllSucceed(t *testing.T) {
	if err := collectAll([]string{"a:1", "b:2"}, func(string) error { return nil }); err != nil {
		t.Errorf("collectAll() = %v, want nil", err)
	}
}

func TestCollectAll_NoAddresses(t *testing.T) {
	err := collectAll(nil, func(string) error { return errors.New("unexpected call") })
	if err != nil {
		t.Errorf("collectAll(nil) = %v, want nil", err)
	}
}

func TestCollectAll_RunsAtMostTwoChecksAtOnce(t *testing.T) {
	addrs := []string{"a:1", "b:2", "c:3"}

	started := make(chan string, len(addrs)) // each check signals here when it begins
	release := make(chan struct{})           // checks block until this is closed

	// If the test fails early, still unblock the checks so no goroutine leaks.
	var once sync.Once
	releaseAll := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseAll)

	done := make(chan error, 1)
	go func() {
		done <- collectAll(addrs, func(addr string) error {
			started <- addr
			<-release
			return nil
		})
	}()

	// Two checks should start right away...
	for i := 0; i < collectWorkers; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatalf("only %d checks started, want %d", i, collectWorkers)
		}
	}

	// ...and the third must not, because both workers are busy. Absence can only
	// be shown by waiting, so give a wrongly-started third check time to appear.
	select {
	case addr := <-started:
		t.Fatalf("%s started while %d checks were already running", addr, collectWorkers)
	case <-time.After(100 * time.Millisecond):
	}

	// Release the two running checks: a worker frees up and takes the third.
	releaseAll()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("third check never started after the first two were released")
	}

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("collectAll() = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("collectAll did not return")
	}
}

func TestCollectAll_PeakConcurrencyNeverExceedsWorkers(t *testing.T) {
	addrs := make([]string, 12)
	for i := range addrs {
		addrs[i] = fmt.Sprintf("host%d:6379", i)
	}

	var running, peak atomic.Int32

	err := collectAll(addrs, func(string) error {
		n := running.Add(1)
		for { // record the highest value seen, safely
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond) // overlap checks so a cap violation shows up
		running.Add(-1)
		return nil
	})
	if err != nil {
		t.Fatalf("collectAll() = %v, want nil", err)
	}

	if got := peak.Load(); got > collectWorkers {
		t.Errorf("peak concurrent checks = %d, want at most %d", got, collectWorkers)
	}
}
