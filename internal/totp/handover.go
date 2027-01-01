package totp

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// handoverReach is how far ahead Handover holds steps. A caller is given one at
// most MaxWait ahead of the time it asks, so this covers one that asks up to
// MaxWait later.
const handoverReach = 2 * MaxWait

// Handover prepares for an account that takes the name to instead of from: a
// step given out under from is taken under to as well, so that its code is not
// given out again. Every other step in reach is held under from until release is
// called, so that none is given out between the two.
func (q *Queue) Handover(from, to string, period time.Duration) (release func(), err error) {
	if period < time.Second || period%time.Second != 0 {
		return nil, errors.New("totp queue: period must be a positive number of seconds")
	}
	var dirs [2]string
	for i, alias := range []string{from, to} {
		if dirs[i], err = q.dir(alias); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(dirs[i], 0o700); err != nil {
			return nil, fmt.Errorf("totp queue: %w", err)
		}
	}
	now := time.Now
	if q.Now != nil {
		now = q.Now
	}
	var held []string
	release = func() {
		for _, path := range held {
			_ = os.Remove(path)
		}
	}
	t := now()
	for k := stepAt(t, period); time.Unix(k*int64(period/time.Second), 0).Sub(t) <= handoverReach; k++ {
		step := strconv.FormatInt(k, 10)
		path := filepath.Join(dirs[0], step)
		err := mark(path)
		if err == nil {
			held = append(held, path)
			continue
		}
		if errors.Is(err, fs.ErrExist) {
			err = mark(filepath.Join(dirs[1], step))
		}
		if err != nil && !errors.Is(err, fs.ErrExist) {
			release()
			return nil, fmt.Errorf("totp queue: %w", err)
		}
	}
	return release, nil
}

// mark creates the marker file at path, which must not exist.
func mark(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}
