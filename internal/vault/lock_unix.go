//go:build darwin || linux

package vault

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// lockFile holds an exclusive lock on a file in the user cache directory, which
// orders the writes of every acred process that shares that directory.
func lockFile(ctx context.Context) (func(), error) {
	fail := func(err error) (func(), error) {
		return nil, fmt.Errorf("lock accounts: %w", err)
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return fail(err)
	}
	dir := filepath.Join(base, "acred")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, "save.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fail(err)
	}
	// Polled, since a blocking flock cannot be cancelled.
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = f.Close() }, nil // closing releases the lock
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return fail(err)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return fail(ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
}
