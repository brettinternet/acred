package totp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
)

// MaxWait is how far ahead a caller may be given a turn. It leaves room for a
// fill within the 60-second default request timeout of TypeScript SDK MCP clients.
const MaxWait = 40 * time.Second

// DefaultMargin is the least time that must remain in the current step for a
// caller to be given it.
const DefaultMargin = 5 * time.Second

// Queue hands out time steps for one account at a time, one caller per step,
// by exclusively creating a marker file per step. It needs no daemon or lock.
// The zero value is ready to use.
type Queue struct {
	// CacheDir is the user cache directory. Empty means os.UserCacheDir().
	CacheDir string
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
	// Margin overrides DefaultMargin when positive.
	Margin time.Duration
}

// Reservation is a reserved time step.
type Reservation struct {
	Step  int64
	Start time.Time
	now   func() time.Time
}

// Wait blocks until the reserved step begins or ctx is done.
func (r *Reservation) Wait(ctx context.Context) error {
	d := r.Start.Sub(r.now())
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Reserve claims the earliest free step for alias that begins within MaxWait,
// skipping the current step if less than the margin remains in it. If none is
// free it returns a totp_busy *acrederr.Error with retry timing.
func (q *Queue) Reserve(alias string, period time.Duration) (*Reservation, error) {
	return q.ReserveWithin(alias, period, MaxWait)
}

// ReserveWithin is Reserve of a step that begins within the time given, for a
// caller that has less than MaxWait left.
func (q *Queue) ReserveWithin(alias string, period, within time.Duration) (*Reservation, error) {
	if period < time.Second || period%time.Second != 0 {
		return nil, errors.New("totp queue: period must be a positive number of seconds")
	}
	now := time.Now
	if q.Now != nil {
		now = q.Now
	}
	margin := DefaultMargin
	if q.Margin > 0 {
		margin = q.Margin
	}
	dir, err := q.dir(alias)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("totp queue: %w", err)
	}

	t := now()
	cur := stepAt(t, period)
	start := func(k int64) time.Time { return time.Unix(k*int64(period/time.Second), 0) }
	prune(dir, cur-1)

	k := cur
	if start(k+1).Sub(t) < margin {
		k++
	}
	for ; start(k).Sub(t) <= within; k++ {
		f, err := os.OpenFile(filepath.Join(dir, strconv.FormatInt(k, 10)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("totp queue: %w", err)
		}
		if err := f.Close(); err != nil {
			return nil, fmt.Errorf("totp queue: %w", err)
		}
		return &Reservation{Step: k, Start: start(k), now: now}, nil
	}

	// Step k is the first not scanned; a later call reaches it MaxWait before it starts.
	after := int64(math.Ceil(start(k).Add(-MaxWait).Sub(t).Seconds()))
	after = max(after, 1)
	return nil, &acrederr.Error{
		Code:    acrederr.TOTPBusy,
		Message: fmt.Sprintf("another sign-in to %q holds every TOTP period in the next %s; retry in %ds", alias, within.Round(time.Second), after),
		Details: map[string]any{
			"retry_after_seconds": after,
			"retry_at":            t.Add(time.Duration(after) * time.Second).UTC().Format(time.RFC3339),
		},
	}
}

// dir is <cache>/acred/totp/<sha256(alias)>; hashing keeps any alias a safe,
// case-exact path component.
func (q *Queue) dir(alias string) (string, error) {
	base := q.CacheDir
	if base == "" {
		var err error
		if base, err = os.UserCacheDir(); err != nil {
			return "", fmt.Errorf("totp queue: %w", err)
		}
	}
	sum := sha256.Sum256([]byte(alias))
	return filepath.Join(base, "acred", "totp", hex.EncodeToString(sum[:])), nil
}

// prune removes markers for steps before oldest. Failures are ignored: a stale
// marker only costs disk space.
func prune(dir string, oldest int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if k, err := strconv.ParseInt(e.Name(), 10, 64); err == nil && k < oldest {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
