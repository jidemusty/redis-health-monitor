package main

import (
	"errors"
	"fmt"
	"sync"
)

// collectWorkers is how many checks we may run at the same time.
const collectWorkers = 2

// collectAll runs collect for every address using a fixed pool of
// collectWorkers goroutines that pull addresses from a shared queue until it
// is closed. A failed check is recorded with its address and does not stop the
// others. It returns all failures joined together, in address order, or nil if
// every check succeeded.
//
// collect must be safe to call from several goroutines at once.
func collectAll(addrs []string, collect func(addr string) error) error {
	// the queue holds the indexes so each result has a slot of its own
	queue := make(chan int, len(addrs))

	for i := range addrs {
		queue <- i
	}
	close(queue) // workers stop when the queue is empty and closed

	// Each worker writes only to the slots of the indexes it took, so no two
	// goroutines touch the same element and no lock is needed.
	results := make([]error, len(addrs))

	var wg sync.WaitGroup
	for w := 0; w < collectWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range queue {
				if err := collect(addrs[i]); err != nil {
					results[i] = fmt.Errorf("%s: %w", addrs[i], err)
				}
			}
		}()
	}

	wg.Wait()

	return errors.Join(results...)
}
