package main

import (
	"context"
	"log"
	"time"
)

// collectPeriodically runs collect once immediately, then again on every tick
// of interval, until ctx is canceled. interval must be positive
// (time.NewTicker panics otherwise).
//
// Rounds run inline, one at a time, so they never overlap. A round that takes
// longer than interval does not start a second one alongside it: the ticker
// keeps at most one pending tick and drops the rest, so the next round starts
// as soon as the slow one finishes, and the missed ticks are not made up.
//
// A failed round is logged and does not stop the loop. The function returns
// once ctx is canceled, after any round in progress has returned.
func collectPeriodically(ctx context.Context, interval time.Duration, collect func(context.Context) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	round := func() {
		if err := collect(ctx); err != nil && ctx.Err() == nil {
			// Errors that arrive after cancellation are shutdown noise, not failures
			log.Printf("collection round failed: %v", err)
		}
	}

	if ctx.Err() != nil {
		return
	}

	round()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// If a tick and cancellation were both ready, select may pick the
			// tick. Check again so we never start a round after cancellation.
			if ctx.Err() != nil {
				return
			}
			round()
		}
	}
}
