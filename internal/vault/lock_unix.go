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
	release, err := LockFile(ctx, filepath.Join(dir, name), wait)
	switch {
	case errors.Is(err, errLockHeld):
		return fail(busy, nil)
	case ctx.Err() != nil && errors.Is(err, ctx.Err()):
		return nil, fmt.Errorf("lock accounts: %w", err)
	case err != nil:
		return failOS(err)
	}
	return release, nil
}

var errLockHeld = errors.New("another process holds the lock")

// LockFile holds an exclusive lock on the file at path, which it creates if it
// is missing, until release. It waits at most wait for another holder.
func LockFile(ctx context.Context, path string, wait time.Duration) (release func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	timeout := time.After(wait)
	poll := min(max(wait/100, time.Millisecond), 20*time.Millisecond)
	// Polled, since a blocking flock cannot be cancelled.
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = f.Close() }, nil // closing releases the lock
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-timeout:
			_ = f.Close()
			return nil, errLockHeld
		case <-time.After(poll):
		}
	}
}
