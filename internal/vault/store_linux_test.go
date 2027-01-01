//go:build linux

package vault

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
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
	whileCreating                   func()
	whileDeleting                   func()
	// unanswered, if set, is how create fails, having saved if savesUnanswered.
	unanswered      error
	savesUnanswered bool
	// isLocked makes the collection locked, which then lists nothing.
	isLocked bool
	// removesUnanswered makes a delete that fails with deleteErr remove the item.
	removesUnanswered bool
}

var errNoReply = dbus.Error{Name: "org.freedesktop.DBus.Error.NoReply"}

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
	if f.isLocked {
		return found, f.searchErr
	}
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

func (f *fakeSecretService) locked(context.Context) (bool, error) { return f.isLocked, f.searchErr }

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

func (f *fakeSecretService) create(ctx context.Context, label string, attrs map[string]string, secret []byte) (dbus.ObjectPath, error) {
	if hook := f.whileCreating; hook != nil {
		hook()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if f.unanswered != nil && !f.savesUnanswered {
		return "", f.unanswered
	}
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
	if f.unanswered != nil {
		return "", f.unanswered
	}
	return path, nil
}

func (f *fakeSecretService) delete(ctx context.Context, path dbus.ObjectPath) error {
	if hook := f.whileDeleting; hook != nil {
		hook()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.deleteErr != nil {
		if f.removesUnanswered {
			delete(f.items, path)
		}
		return f.deleteErr
	}
	if _, ok := f.items[path]; !ok {
		return errGone
	}
	delete(f.items, path)
	return nil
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
			if second > 1 && (!acrederr.IsCode(err, acrederr.StoreUnavailable) || !errors.Is(err, ErrSaved)) {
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

// A save that has begun to write ends, so that a cancelled one does not leave a
// new item in use and report only that it was cancelled.
func TestSecretServiceCancelledPut(t *testing.T) {
	f := &fakeSecretService{}
	s := f.store()
	if err := s.Put(t.Context(), "github", meta(1), []byte("v1")); err != nil {
		t.Fatal(err)
	}
	holds := func(want string) {
		t.Helper()
		_, secret, err := s.Get(context.Background(), "github")
		if err != nil || string(secret) != want || len(f.items) != 1 {
			t.Fatalf("secret = %s, %v, of %d items; want %s alone", secret, err, len(f.items), want)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	f.afterSearch = cancel
	err := s.Put(ctx, "github", meta(2), []byte("v2"))
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "nothing changed") {
		t.Fatalf("cancelled before writing: %v", err)
	}
	holds("v1")

	ctx, cancel = context.WithCancel(t.Context())
	f.whileCreating = cancel
	if err := s.Put(ctx, "github", meta(3), []byte("v3")); err != nil {
		t.Fatalf("cancelled while writing: %v", err)
	}
	holds("v3")
}

func TestSecretServiceCancelledDelete(t *testing.T) {
	f := &fakeSecretService{}
	s := f.store()
	// Two items, as a replacement that could not remove the older one leaves.
	for second := 1; second <= 2; second++ {
		f.deleteErr = errors.New("connection lost")
		_ = s.Put(t.Context(), "github", meta(second), []byte(testPassword))
		f.deleteErr = nil
	}

	ctx, cancel := context.WithCancel(t.Context())
	f.afterSearch = cancel
	err := s.Delete(ctx, "github")
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "nothing changed") || len(f.items) != 2 {
		t.Fatalf("cancelled before writing: %v, %d items", err, len(f.items))
	}

	ctx, cancel = context.WithCancel(t.Context())
	f.whileDeleting = cancel
	if err := s.Delete(ctx, "github"); err != nil || len(f.items) != 0 {
		t.Fatalf("cancelled while writing: %v, %d items", err, len(f.items))
	}
}

// The error of a save that the keyring did not answer says which item
// is in use, or how to find out.
func TestSecretServiceUnansweredPut(t *testing.T) {
	for name, tc := range map[string]struct {
		saves, answers bool
		cause          error
		says           string
		fails          error // nil is the time limit
	}{
		"saved":     {true, true, ErrSaved, "what was saved, which is in use", nil},
		"not saved": {false, true, ErrUnsettled, "what it held before is in use, though it may still save it", nil},
		"no answer": {false, false, ErrUnsettled, "not known; restart", nil},
		// The bus's answer for a service that died, and a lost connection.
		"died, saved":  {true, true, ErrSaved, "what was saved, which is in use", errNoReply},
		"died, unseen": {true, false, ErrUnsettled, "not known; restart", errNoReply},
		"closed":       {true, true, ErrSaved, "what was saved, which is in use", io.EOF},
		// Started anew by the bus, it is locked and lists nothing.
		"died, locked": {true, true, ErrUnsettled, "not known; restart", errNoReply},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeSecretService{}
			s := f.store()
			if err := s.Put(t.Context(), "github", meta(1), []byte("v1")); err != nil {
				t.Fatal(err)
			}
			f.unanswered, f.savesUnanswered = cmp.Or(tc.fails, error(context.DeadlineExceeded)), tc.saves
			if !tc.answers {
				f.whileCreating = func() { f.searchErr = context.DeadlineExceeded }
			}
			if name == "died, locked" {
				f.whileCreating = func() { f.isLocked = true }
			}
			err := s.Put(t.Context(), "github", meta(2), []byte("v2"))
			if !acrederr.IsCode(err, acrederr.StoreUnavailable) || !errors.Is(err, tc.cause) ||
				!errors.Is(err, ErrNoAnswer) || !strings.Contains(err.Error(), tc.says) {
				t.Fatalf("Put = %v", err)
			}
		})
	}
}

// A removal that the keyring did not answer says whether the item is still
// there, or how to find out.
func TestSecretServiceUnansweredDelete(t *testing.T) {
	for name, tc := range map[string]struct {
		alias            string
		removes, answers bool
		says             string
	}{
		"removed":        {"github", true, true, "no longer holds the account, which is removed"},
		"not removed":    {"github", false, true, "still holds the account when asked again"},
		"no answer":      {"github", true, false, "whether the account is still there is not known"},
		"token, unknown": {tokenPrefix + "op", false, false, "then see with acred token list"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeSecretService{}
			s := f.store()
			if err := s.Put(t.Context(), tc.alias, meta(1), []byte("v1")); err != nil {
				t.Fatal(err)
			}
			f.deleteErr, f.removesUnanswered = context.DeadlineExceeded, tc.removes
			if !tc.answers {
				f.whileDeleting = func() { f.searchErr = context.DeadlineExceeded }
			}
			err := s.Delete(t.Context(), tc.alias)
			if !acrederr.IsCode(err, acrederr.StoreUnavailable) || !errors.Is(err, ErrNoAnswer) ||
				!strings.Contains(err.Error(), tc.says) {
				t.Fatalf("Delete = %v", err)
			}
		})
	}
}

// A removal or a rename whose save is not answered before it begins has changed
// nothing, and says that only.
func TestSecretServiceUnansweredBeforeDelete(t *testing.T) {
	f := &fakeSecretService{searchErr: context.DeadlineExceeded}
	err := f.store().Delete(t.Context(), "github")
	if !errors.Is(err, ErrNoAnswer) || !strings.Contains(err.Error(), "the removal did not begin, so nothing changed") {
		t.Fatalf("Delete = %v", err)
	}

	f = &fakeSecretService{}
	s := f.store()
	s.useCacheDir(t.TempDir())
	service := &Service{Store: s}
	account := Account{Alias: "github", Password: testPassword, CreatedVia: CreatedViaCLI}
	account.Origins = []string{"https://github.com"}
	summary, err := service.SaveIf(t.Context(), account, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The account is read, and the new name looked for, before the save.
	searches := 0
	var count func()
	count = func() {
		if searches++; searches == 3 {
			f.searchErr = context.DeadlineExceeded
			return
		}
		f.afterSearch = count
	}
	f.afterSearch = count
	_, err = service.Rename(t.Context(), summary, "work", nil)
	if !errors.Is(err, ErrNoAnswer) || !strings.Contains(err.Error(), "the save did not begin, so nothing changed") ||
		strings.Contains(err.Error(), "may exist") {
		t.Fatalf("Rename = %v", err)
	}
}

// A restore writes an earlier saved_at, so what it saved is not in use while a
// later item stays.
func TestSecretServiceEarlierPut(t *testing.T) {
	for name, tc := range map[string]struct {
		fault func(*fakeSecretService)
		cause error // ErrSaved, ErrUnsettled, or neither
		says  string
	}{
		"not removed": {func(f *fakeSecretService) { f.deleteErr = errors.New("connection lost") }, nil,
			"saved later is still in use"},
		"unanswered create": {func(f *fakeSecretService) { f.unanswered, f.savesUnanswered = context.DeadlineExceeded, true }, nil,
			"saved later is in use; restart"},
		"unanswered removal, carried out": {func(f *fakeSecretService) {
			f.deleteErr, f.removesUnanswered = context.DeadlineExceeded, true
		}, ErrSaved, "did not answer, but it holds what was saved, which is in use"},
		"unanswered removal, not carried out": {func(f *fakeSecretService) { f.deleteErr = context.DeadlineExceeded },
			ErrUnsettled, "saved later is in use now and may still be removed"},
		"removal carried out by a service that died": {func(f *fakeSecretService) {
			f.deleteErr, f.removesUnanswered = errNoReply, true
		}, ErrSaved, "did not answer, but it holds what was saved, which is in use"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeSecretService{}
			s := f.store()
			if err := s.Put(t.Context(), "github", meta(2), []byte("later")); err != nil {
				t.Fatal(err)
			}
			tc.fault(f)
			err := s.Put(t.Context(), "github", meta(1), []byte("earlier"))
			// It was written, whether or not it is in use.
			if err == nil || !strings.Contains(err.Error(), tc.says) || !MayBeWritten(err) ||
				errors.Is(err, ErrSaved) != (tc.cause == ErrSaved) ||
				errors.Is(err, ErrUnsettled) != (tc.cause == ErrUnsettled) {
				t.Fatalf("Put = %v", err)
			}
		})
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
	store, err := Open(Options{})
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
			store, err := Open(Options{})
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
	store, err := Open(Options{})
	if err != nil {
		t.Fatal(err)
	}
	exerciseStore(t, store, "acred-live-test")
}
