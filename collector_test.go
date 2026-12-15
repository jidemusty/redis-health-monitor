package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// captureLog sends the standard logger's output to a buffer for the test.
// Read the buffer only after collectPeriodically has returned.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(previous) })
	return &buf
}

// startCollector runs collectPeriodically in a goroutine and returns a channel
// that is closed when it returns.
func startCollector(ctx context.Context, interval time.Duration, collect func(context.Context) error) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		collectPeriodically(ctx, interval, collect)
	}()
	return done
}

func waitFor(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestCollectPeriodically_FirstRoundIsImmediate(t *testing.T) {
	captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	called := make(chan struct{}, 1)
	// An hour-long interval: if the first round waited for a tick, it would never come.
	done := startCollector(ctx, time.Hour, func(context.Context) error {
		called <- struct{}{}
		return nil
	})

	waitFor(t, called, "the first round, which should not wait for a tick")
	cancel()
	waitFor(t, done, "collectPeriodically to return")
}

func TestCollectPeriodically_RepeatsOnEachTick(t *testing.T) {
	captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	called := make(chan struct{}, 10)
	done := startCollector(ctx, 10*time.Millisecond, func(context.Context) error {
		called <- struct{}{}
		return nil
	})

	for i := 1; i <= 3; i++ {
		waitFor(t, called, "round "+string(rune('0'+i)))
	}
	cancel()
	waitFor(t, done, "collectPeriodically to return")
}

func TestCollectPeriodically_ContinuesAfterError(t *testing.T) {
	logs := captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var calls atomic.Int32
	reachedThree := make(chan struct{})
	done := startCollector(ctx, 10*time.Millisecond, func(context.Context) error {
		n := calls.Add(1)
		if n == 3 {
			close(reachedThree)
		}
		if n <= 2 {
			return errors.New("boom")
		}
		return nil
	})

	waitFor(t, reachedThree, "a third round after two failed ones")
	cancel()
	waitFor(t, done, "collectPeriodically to return")

	if got := strings.Count(logs.String(), "boom"); got < 2 {
		t.Errorf("logged %d failures mentioning boom, want at least 2; log = %q", got, logs.String())
	}
}

func TestCollectPeriodically_StopsOnCancel(t *testing.T) {
	logs := captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())

	var calls atomic.Int32
	firstStarted := make(chan struct{})
	done := startCollector(ctx, 5*time.Millisecond, func(ctx context.Context) error {
		if calls.Add(1) == 1 {
			close(firstStarted)
		}
		<-ctx.Done() // a round that is still running when cancellation arrives
		return ctx.Err()
	})

	waitFor(t, firstStarted, "the first round")
	cancel()
	waitFor(t, done, "collectPeriodically to return after cancellation")

	// No further rounds start once it has returned.
	after := calls.Load()
	time.Sleep(50 * time.Millisecond) // ten intervals
	if got := calls.Load(); got != after {
		t.Errorf("calls went from %d to %d after cancellation, want no new rounds", after, got)
	}
	if logs.Len() != 0 {
		t.Errorf("logged %q, want nothing: an error caused by cancellation is not a failure", logs.String())
	}
}

func TestCollectPeriodically_AlreadyCanceledRunsNothing(t *testing.T) {
	captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var calls atomic.Int32
	done := startCollector(ctx, time.Millisecond, func(context.Context) error {
		calls.Add(1)
		return nil
	})

	waitFor(t, done, "collectPeriodically to return")
	if got := calls.Load(); got != 0 {
		t.Errorf("calls = %d, want 0 for a context canceled before the start", got)
	}
}

func TestCollectPeriodically_SlowRoundsNeverOverlap(t *testing.T) {
	captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())

	const (
		interval = 10 * time.Millisecond
		roundLen = 35 * time.Millisecond // 3.5 intervals per round
		runFor   = 200 * time.Millisecond
	)

	var running, peak, calls atomic.Int32
	done := startCollector(ctx, interval, func(context.Context) error {
		calls.Add(1)
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(roundLen)
		running.Add(-1)
		return nil
	})

	time.Sleep(runFor)
	cancel()
	waitFor(t, done, "collectPeriodically to return")

	if got := peak.Load(); got != 1 {
		t.Errorf("peak concurrent rounds = %d, want 1", got)
	}
	// 200ms of 10ms ticks is about 20 ticks. Rounds take 35ms and missed ticks
	// are dropped, so roughly 6 rounds ran. The bound is loose to avoid flakiness.
	if got := calls.Load(); got < 2 || got > 10 {
		t.Errorf("rounds = %d, want about 6 (far fewer than the ~20 ticks)", got)
	}
}
