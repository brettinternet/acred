package vault

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMemoryStore(t *testing.T) {
	exerciseStore(t, &MemoryStore{}, "github")
}

func meta(second int) []byte {
	return fmt.Appendf(nil, `{"saved_at":"2026-01-02T03:04:%02dZ"}`, second)
}

// exerciseStore is what holds for any Store: the memory and file stores, and a
// fake or real keyring.
func exerciseStore(t *testing.T, store Store, alias string) {
	t.Helper()
	ctx := context.Background()
	t.Setenv("XDG_CACHE_HOME", t.TempDir()) // never the user's lock file
	other := alias + "-other"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%v: %v", err, errors.Unwrap(err))
		}
	}
	check := func(wantMeta []byte, wantSecret string) {
		t.Helper()
		m, sec, err := store.Get(ctx, alias)
		must(err)
		if string(m) != string(wantMeta) || string(sec) != wantSecret {
			t.Fatalf("Get = %s, %d bytes", m, len(sec))
		}
		m, err = store.Metadata(ctx, alias)
		must(err)
		if string(m) != string(wantMeta) {
			t.Fatalf("Metadata = %s", m)
		}
		records, err := store.List(ctx)
		must(err)
		var got []string
		for _, r := range records {
			if strings.HasPrefix(r.Alias, alias) {
				got = append(got, r.Alias+"="+string(r.Metadata))
			}
		}
		want := fmt.Sprintf("[%s=%s %s=%s]", alias, wantMeta, other, meta(1))
		if fmt.Sprint(got) != want {
			t.Fatalf("List = %v, want %s", got, want)
		}
	}

	must(store.Put(ctx, other, meta(1), []byte(`{"p":"other"}`)))
	must(store.Put(ctx, alias, meta(1), []byte(`{"p":"one"}`)))
	check(meta(1), `{"p":"one"}`)
	must(store.Put(ctx, alias, meta(1), []byte(`{"p":"same-metadata"}`)))
	check(meta(1), `{"p":"same-metadata"}`)
	must(store.Put(ctx, alias, meta(2), []byte(`{"p":"two"}`)))
	check(meta(2), `{"p":"two"}`)

	must(store.Delete(ctx, alias))
	_, _, getErr := store.Get(ctx, alias)
	_, metaErr := store.Metadata(ctx, alias)
	for _, err := range []error{getErr, metaErr, store.Delete(ctx, alias)} {
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("after Delete: %v", err)
		}
	}
	must(store.Delete(ctx, other))

	// Concurrent saves and reads of one alias all succeed, though items vanish under them.
	var wg sync.WaitGroup
	for writer := range 2 {
		wg.Go(func() {
			for i := range 20 {
				if err := store.Put(ctx, alias, meta(writer*20+i), []byte(`{}`)); err != nil {
					t.Errorf("concurrent Put: %v: %v", err, errors.Unwrap(err))
				}
				if _, _, err := store.Get(ctx, alias); err != nil {
					t.Errorf("concurrent Get: %v: %v", err, errors.Unwrap(err))
				}
				if _, err := store.List(ctx); err != nil {
					t.Errorf("concurrent List: %v: %v", err, errors.Unwrap(err))
				}
			}
		})
	}
	wg.Wait()
	must(store.Delete(ctx, alias))

	// Aliases that fold to one file name, or differ only in normalization, or are
	// longer than a file name, are each their own item.
	aliases := []string{alias + "-é", alias + "-e\u0301", alias + "-É", alias + "-" + strings.Repeat("long", 100)}
	for i, a := range aliases {
		must(store.Put(ctx, a, meta(i), []byte(a)))
	}
	for i, a := range aliases {
		m, sec, err := store.Get(ctx, a)
		must(err)
		if string(m) != string(meta(i)) || string(sec) != a {
			t.Fatalf("Get %q = %s, %q", a, m, sec)
		}
	}
	for _, a := range aliases {
		must(store.Delete(ctx, a))
	}

	// One saver at a time: a second waits, or gives up when its context ends.
	unlock, err := store.Lock(ctx)
	must(err)
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	second := make(chan error, 1)
	go func() {
		release, err := store.Lock(short)
		if err == nil {
			release()
		}
		second <- err
	}()
	select {
	case err = <-second:
		unlock()
	case <-time.After(300 * time.Millisecond):
		unlock()
		err = <-second
	}
	if err == nil {
		t.Fatal("Lock had two holders")
	}
	unlock, err = store.Lock(ctx)
	must(err)
	unlock()
}
