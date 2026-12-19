//go:build !unix

package update

import (
	"context"
	"fmt"
	"sync"
	"time"
)

var (
	fallbackMu    sync.Mutex
	fallbackLocks = map[string]bool{}
)

// LockDir is the in-process fallback for platforms without flock.
func LockDir(ctx context.Context, dir string, poll time.Duration) (func() error, error) {
	if poll <= 0 {
		poll = 100 * time.Millisecond
	}
	for {
		fallbackMu.Lock()
		if !fallbackLocks[dir] {
			fallbackLocks[dir] = true
			fallbackMu.Unlock()
			return func() error {
				fallbackMu.Lock()
				delete(fallbackLocks, dir)
				fallbackMu.Unlock()
				return nil
			}, nil
		}
		fallbackMu.Unlock()
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for update lock on %s: %w", dir, ctx.Err())
		case <-time.After(poll):
		}
	}
}
