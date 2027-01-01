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

	"github.com/brettinternet/acred/internal/acrederr"
)

// saveLock is the Lock of the stores that other processes share.
type saveLock struct{ cacheDir string }

// Lock orders the saves of this user's acred processes.
func (l *saveLock) Lock(ctx context.Context) (func(), error) {
	return lockFile(ctx, l.cacheDir, lockWait)
}

// LockRegistration orders the passkey registrations of this user's acred
// processes.
func (l *saveLock) LockRegistration(ctx context.Context) (func(), error) {
	return flock(ctx, l.cacheDir, "register.lock", lockWait, "another call is registering a passkey, "+
		"so none was saved by this one; run the command again once that one has ended")
}

func (l *saveLock) useCacheDir(dir string) { l.cacheDir = dir }

// lockFile is the save lock, which orders the writes of every acred process
// that shares cacheDir. It waits at most wait for another holder.
func lockFile(ctx context.Context, cacheDir string, wait time.Duration) (func(), error) {
	// The holder may be alive and waiting at a keyring prompt.
	return flock(ctx, cacheDir, "save.lock", wait, "another acred process is saving an account; retry")
}

// flock holds an exclusive lock on the file name under cacheDir, or else the
// user cache directory. busy says that another holder kept it for all of wait.
func flock(ctx context.Context, cacheDir, name string, wait time.Duration, busy string) (func(), error) {
	fail := func(message string, err error) (func(), error) {
		return nil, &acrederr.Error{Code: acrederr.StoreUnavailable, Message: message, Err: err}
	}
	failOS := func(err error) (func(), error) {
		return fail("cannot lock accounts for saving: "+err.Error(), err)
	}
	base := cacheDir
	if base == "" {
		var err error
		if base, err = os.UserCacheDir(); err != nil {
			return failOS(err)
		}
	}
	dir := filepath.Join(base, "acred")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return failOS(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return failOS(err)
	}
	timeout := time.After(wait)
	// Polled, since a blocking flock cannot be cancelled.
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = f.Close() }, nil // closing releases the lock
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return failOS(err)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, fmt.Errorf("lock accounts: %w", ctx.Err())
		case <-timeout:
			_ = f.Close()
			return fail(busy, nil)
		case <-time.After(20 * time.Millisecond):
		}
	}
}
