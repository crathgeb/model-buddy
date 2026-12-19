//go:build unix

package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// LockDir takes an exclusive flock on the directory itself, polling every
// poll interval until ctx ends. The returned func releases the lock. The
// descriptor is close-on-exec, so a successful syscall.Exec drops the lock.
func LockDir(ctx context.Context, dir string, poll time.Duration) (func() error, error) {
	if poll <= 0 {
		poll = 100 * time.Millisecond
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s for locking: %w", dir, err)
	}
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return func() error {
				uerr := unix.Flock(int(f.Fd()), unix.LOCK_UN)
				cerr := f.Close()
				if uerr != nil {
					return uerr
				}
				return cerr
			}, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN) && !errors.Is(err, unix.EINTR) {
			_ = f.Close()
			return nil, fmt.Errorf("flock %s: %w", dir, err)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, fmt.Errorf("waiting for update lock on %s: %w", dir, ctx.Err())
		case <-time.After(poll):
		}
	}
}
