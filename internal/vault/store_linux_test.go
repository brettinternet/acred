//go:build linux

package vault

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/godbus/dbus/v5"
)

type fakeItem struct {
	label  string
	attrs  map[string]string
	secret []byte
}

// fakeSecretService stands in for the default collection.
type fakeSecretService struct {
	mu          sync.Mutex // held while a client is open
	items       map[dbus.ObjectPath]fakeItem
	next        int
	secretReads int
	open        int

	unlockErr, searchErr, deleteErr error
	attributesErr                   error
	afterSearch                     func() // runs once, as another process would
}

// gnome-keyring's answer for a deleted item's path.
var errGone = dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod"}

func (f *fakeSecretService) store() *secretServiceStore {
	return &secretServiceStore{dial: func(context.Context) (secretClient, error) {
		f.mu.Lock()
		f.open++
		return f, nil
	}}
}

func (f *fakeSecretService) unlock(context.Context) error { return f.unlockErr }

func (f *fakeSecretService) close() {
	f.open--
	f.mu.Unlock()
}

func (f *fakeSecretService) search(_ context.Context, attrs map[string]string) ([]dbus.ObjectPath, error) {
	var found []dbus.ObjectPath
next:
	for path, it := range f.items {
		for k, v := range attrs {
			if it.attrs[k] != v {
				continue next
			}
		}
		found = append(found, path)
	}
	if hook := f.afterSearch; hook != nil {
		f.afterSearch = nil
		hook()
	}
	return found, f.searchErr
}

func (f *fakeSecretService) attributes(_ context.Context, path dbus.ObjectPath) (map[string]string, error) {
	if f.attributesErr != nil {
		return nil, f.attributesErr
	}
	it, ok := f.items[path]
	if !ok {
		return nil, errGone
	}
	return maps.Clone(it.attrs), nil
}

func (f *fakeSecretService) secret(_ context.Context, path dbus.ObjectPath) ([]byte, error) {
	f.secretReads++
	it, ok := f.items[path]
	if !ok {
		return nil, errGone
	}
	return it.secret, nil
}

func (f *fakeSecretService) create(_ context.Context, label string, attrs map[string]string, secret []byte) (dbus.ObjectPath, error) {
	if f.items == nil {
		f.items = make(map[dbus.ObjectPath]fakeItem)
	}
	for path, it := range f.items {
		if maps.Equal(it.attrs, attrs) {
			f.items[path] = fakeItem{label, attrs, secret}
			return path, nil
		}
	}
	f.next++
	path := dbus.ObjectPath(fmt.Sprintf("/item/%d", f.next))
	f.items[path] = fakeItem{label, attrs, secret}
	return path, nil
}

func (f *fakeSecretService) delete(_ context.Context, path dbus.ObjectPath) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if _, ok := f.items[path]; !ok {
		return errGone
	}
	delete(f.items, path)
	return nil
}

func meta(second int) []byte {
	return fmt.Appendf(nil, `{"saved_at":"2026-01-02T03:04:%02dZ"}`, second)
}

// exerciseStore runs the Store contract against a fake or a real keyring.
func exerciseStore(t *testing.T, store Store, alias string) {
	t.Helper()
	ctx := context.Background()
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
}

func TestSecretServiceStore(t *testing.T) {
	f := &fakeSecretService{}
	exerciseStore(t, f.store(), "github")
	if len(f.items) != 0 || f.open != 0 {
		t.Fatalf("left %d items and %d open clients", len(f.items), f.open)
	}
}

func TestSecretServiceItemShape(t *testing.T) {
	ctx := context.Background()
	f := &fakeSecretService{}
	s := f.store()
	for second := 1; second <= 2; second++ {
		if err := s.Put(ctx, "github", meta(second), []byte(testPassword)); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.items) != 1 {
		t.Fatalf("replace left %d items", len(f.items))
	}
	for _, it := range f.items {
		want := map[string]string{"application": "acred", "alias": "github", "metadata": string(meta(2))}
		if it.label != "acred: github" || !maps.Equal(it.attrs, want) {
			t.Fatalf("item = %q %v", it.label, it.attrs)
		}
	}
	if _, err := s.Metadata(ctx, "github"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.List(ctx); err != nil {
		t.Fatal(err)
	}
	if f.secretReads != 0 {
		t.Fatalf("Put, Metadata, and List read the secret %d times", f.secretReads)
	}
}

func TestSecretServiceInterruptedPut(t *testing.T) {
	ctx := context.Background()
	f := &fakeSecretService{}
	s := f.store()
	// interrupt leaves one item per Put: saved_at 1, 2, ... n.
	interrupt := func(n int) {
		t.Helper()
		f.deleteErr = errors.New("connection lost")
		for second := 1; second <= n; second++ {
			err := s.Put(ctx, "github", meta(second), fmt.Appendf(nil, "v%d", second))
			if second > 1 && !acrederr.IsCode(err, acrederr.StoreUnavailable) {
				t.Fatalf("interrupted Put: %v", err)
			}
		}
		f.deleteErr = nil
		if len(f.items) != n {
			t.Fatalf("%d items, want %d", len(f.items), n)
		}
	}

	interrupt(3)
	// Map iteration is random, so repeat to catch a read that picks any item.
	for range 20 {
		m, sec, err := s.Get(ctx, "github")
		if err != nil || string(m) != string(meta(3)) || string(sec) != "v3" {
			t.Fatalf("Get = %s, %s, %v", m, sec, err)
		}
		records, err := s.List(ctx)
		if err != nil || len(records) != 1 || string(records[0].Metadata) != string(meta(3)) {
			t.Fatalf("List = %+v, %v", records, err)
		}
	}
	if err := s.Put(ctx, "github", meta(4), []byte("v4")); err != nil {
		t.Fatal(err)
	}
	if len(f.items) != 1 {
		t.Fatalf("Put left %d items", len(f.items))
	}

	f.items = nil
	interrupt(3)
	if err := s.Delete(ctx, "github"); err != nil {
		t.Fatal(err)
	}
	if len(f.items) != 0 {
		t.Fatalf("Delete left %d items", len(f.items))
	}
}

// Another process replaces or removes the item between a search and its use.
func TestSecretServiceConcurrentChange(t *testing.T) {
	ctx := context.Background()
	f := &fakeSecretService{}
	s := f.store()
	replace := func(second int) {
		f.afterSearch = func() {
			f.items = nil
			if _, err := f.create(ctx, "acred: github", map[string]string{
				"application": "acred", "alias": "github", "metadata": string(meta(second)),
			}, []byte("new")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.Put(ctx, "github", meta(1), []byte("old")); err != nil {
		t.Fatal(err)
	}
	replace(2)
	if m, sec, err := s.Get(ctx, "github"); err != nil || string(m) != string(meta(2)) || string(sec) != "new" {
		t.Fatalf("Get = %s, %s, %v", m, sec, err)
	}
	replace(3)
	if records, err := s.List(ctx); err != nil || len(records) != 1 || string(records[0].Metadata) != string(meta(3)) {
		t.Fatalf("List = %+v, %v", records, err)
	}
	f.afterSearch = func() { f.items = nil }
	if err := s.Put(ctx, "github", meta(4), []byte("v4")); err != nil {
		t.Fatalf("Put = %v", err)
	}
}

// A provider that reports an existing item as gone must not turn into success.
func TestSecretServiceFalselyGone(t *testing.T) {
	ctx := context.Background()
	f := &fakeSecretService{}
	s := f.store()
	if err := s.Put(ctx, "github", meta(1), []byte(testPassword)); err != nil {
		t.Fatal(err)
	}
	fails := func(op string, err error) {
		t.Helper()
		if !acrederr.IsCode(err, acrederr.StoreUnavailable) {
			t.Errorf("%s = %v, want store_unavailable", op, err)
		}
	}

	f.deleteErr = errGone
	fails("Delete", s.Delete(ctx, "github"))
	fails("replacing Put", s.Put(ctx, "github", meta(2), []byte("v2")))
	f.deleteErr = nil

	f.attributesErr = errGone
	items := len(f.items)
	_, listErr := s.List(ctx)
	_, metaErr := s.Metadata(ctx, "github")
	fails("List", listErr)
	fails("Metadata", metaErr)
	fails("Delete", s.Delete(ctx, "github"))
	fails("Put", s.Put(ctx, "github", meta(3), []byte("v3")))
	if len(f.items) != items {
		t.Errorf("%d items, want %d", len(f.items), items)
	}
}

func TestSecretServiceUnresponsiveBus(t *testing.T) {
	socket := t.TempDir() + "/bus"
	listener, err := net.Listen("unix", socket) // accepts into its backlog, never answers
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+socket)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	store, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.List(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("List = %v, want deadline exceeded", err)
	}
}

func TestSecretServiceFailures(t *testing.T) {
	ctx := context.Background()
	tests := map[string]struct {
		fake  *fakeSecretService
		code  string
		cause error
	}{
		"prompt dismissed": {&fakeSecretService{unlockErr: errPromptDismissed}, acrederr.StoreDenied, ErrNotUnlocked},
		"still locked":     {&fakeSecretService{searchErr: dbus.Error{Name: "org.freedesktop.Secret.Error.IsLocked"}}, acrederr.StoreDenied, ErrNotUnlocked},
		"no provider":      {&fakeSecretService{unlockErr: dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown"}}, acrederr.StoreUnavailable, ErrNoProvider},
		"no collection":    {&fakeSecretService{unlockErr: errNoCollection}, acrederr.StoreUnavailable, ErrNoCollection},
		// A provider's error text must not reach callers.
		"provider error": {&fakeSecretService{searchErr: dbus.Error{Name: "x.Failed", Body: []any{testPassword}}}, acrederr.StoreUnavailable, nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			s := tc.fake.store()
			_, listErr := s.List(ctx)
			_, metaErr := s.Metadata(ctx, "github")
			_, _, getErr := s.Get(ctx, "github")
			putErr := s.Put(ctx, "github", meta(1), []byte(testPassword))
			for _, err := range []error{listErr, metaErr, getErr, putErr, s.Delete(ctx, "github")} {
				if !acrederr.IsCode(err, tc.code) || tc.cause != nil && !errors.Is(err, tc.cause) {
					t.Fatalf("err = %v, want %s from %v", err, tc.code, tc.cause)
				}
				if strings.Contains(err.Error(), testPassword) {
					t.Fatalf("error exposes a secret: %v", err)
				}
			}
			if tc.fake.open != 0 || len(tc.fake.items) != 0 {
				t.Fatalf("%d open clients, %d items", tc.fake.open, len(tc.fake.items))
			}
		})
	}
}

func TestSecretServiceHeadless(t *testing.T) {
	for name, address := range map[string]string{"unset": "", "no bus": "unix:path=/nonexistent/bus"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("DBUS_SESSION_BUS_ADDRESS", address)
			store, err := Open()
			if err != nil {
				t.Fatal(err)
			}
			_, err = store.List(context.Background())
			if !acrederr.IsCode(err, acrederr.StoreUnavailable) || !errors.Is(err, ErrNoBus) {
				t.Fatalf("List = %v, want store_unavailable", err)
			}
		})
	}
}

// TestLiveSecretService writes to the keyring on the session bus. Run it only
// against a throwaway one; see docs/design.md.
func TestLiveSecretService(t *testing.T) {
	if os.Getenv("ACRED_TEST_LIVE_KEYRING") != "1" {
		t.Skip("set ACRED_TEST_LIVE_KEYRING=1 under a disposable D-Bus session")
	}
	store, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	exerciseStore(t, store, "acred-live-test")
}
