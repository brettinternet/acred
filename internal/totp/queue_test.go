package totp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
)

// base is the start of step 1000 at a 30-second period and step 3000 at 10 seconds.
var base = time.Unix(30_000, 0)

func fixedQueue(t *testing.T, now time.Time) *Queue {
	t.Helper()
	return &Queue{CacheDir: t.TempDir(), Now: func() time.Time { return now }}
}

func markerDir(q *Queue, alias string) string {
	sum := sha256.Sum256([]byte(alias))
	return filepath.Join(q.CacheDir, "acred", "totp", hex.EncodeToString(sum[:]))
}

func markers(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestReserveSkipsShortStep(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		offset time.Duration
		want   int64
	}{
		{20 * time.Second, 1000}, // 10s left
		{25 * time.Second, 1000}, // exactly the margin left
		{26 * time.Second, 1001}, // 4s left
	} {
		q := fixedQueue(t, base.Add(tc.offset))
		r, err := q.Reserve("github", 30*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if r.Step != tc.want || !r.Start.Equal(time.Unix(tc.want*30, 0)) {
			t.Errorf("at +%s: step %d start %s, want %d", tc.offset, r.Step, r.Start, tc.want)
		}
		if _, err := os.Stat(filepath.Join(markerDir(q, "github"), strconv.FormatInt(tc.want, 10))); err != nil {
			t.Errorf("marker: %v", err)
		}
	}
}

func TestReserveConcurrentThenBusy(t *testing.T) {
	t.Parallel()

	// At a 10-second period with 9s left, steps starting at +0, +9, +19, +29,
	// and +39 seconds are within reach.
	now := base.Add(time.Second)
	q := fixedQueue(t, now)
	const n = 5
	steps := make([]int64, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			r, err := q.Reserve("github", 10*time.Second)
			if err != nil {
				t.Error(err)
				return
			}
			steps[i] = r.Step
		})
	}
	wg.Wait()
	slices.Sort(steps)
	if want := []int64{3000, 3001, 3002, 3003, 3004}; !slices.Equal(steps, want) {
		t.Fatalf("steps = %v, want %v", steps, want)
	}

	_, err := q.Reserve("github", 10*time.Second)
	var e *acrederr.Error
	if !errors.As(err, &e) || e.Code != acrederr.TOTPBusy {
		t.Fatalf("err = %v, want totp_busy", err)
	}
	// Step 3005 starts at +49s and comes within reach 9 seconds from now.
	if e.Details["retry_after_seconds"] != int64(9) {
		t.Errorf("retry_after_seconds = %v", e.Details["retry_after_seconds"])
	}
	if want := now.Add(9 * time.Second).UTC().Format(time.RFC3339); e.Details["retry_at"] != want {
		t.Errorf("retry_at = %v, want %s", e.Details["retry_at"], want)
	}
	if got := markers(t, markerDir(q, "github")); len(got) != n {
		t.Errorf("busy reservation left markers %v", got)
	}

	// Another account, even one differing only in case, has its own queue.
	r, err := q.Reserve("GitHub", 10*time.Second)
	if err != nil || r.Step != 3000 {
		t.Errorf("other account: step %v, err %v", r, err)
	}
}

func TestReservePrunesExpiredMarkers(t *testing.T) {
	t.Parallel()

	q := fixedQueue(t, base.Add(10*time.Second))
	dir := markerDir(q, "github")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"997", "998", "999", "1000", "notes"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r, err := q.Reserve("github", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if r.Step != 1001 {
		t.Errorf("step = %d, want 1001 past the existing marker", r.Step)
	}
	if got, want := markers(t, dir), []string{"1000", "1001", "999", "notes"}; !slices.Equal(got, want) {
		t.Errorf("markers = %v, want %v", got, want)
	}
}

func TestReservationWait(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		q := &Queue{CacheDir: t.TempDir()}
		var rs []*Reservation
		for range 2 {
			r, err := q.Reserve("github", 30*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			rs = append(rs, r)
		}
		if err := rs[1].Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		if now := time.Now(); now.Before(rs[1].Start) || now.After(rs[1].Start.Add(time.Second)) {
			t.Errorf("woke at %s, want %s", now, rs[1].Start)
		}
		// A step that has begun needs no wait.
		if err := rs[0].Wait(t.Context()); err != nil {
			t.Errorf("started step: %v", err)
		}

		r, err := q.Reserve("github", 30*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			time.Sleep(time.Second)
			cancel()
		}()
		start := time.Now()
		if err := r.Wait(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("Wait after cancel = %v", err)
		}
		if time.Since(start) != time.Second {
			t.Errorf("cancel took %s", time.Since(start))
		}
	})
}
