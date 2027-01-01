package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

func TestTUIStarts(t *testing.T) {
	h := newHarness(t)
	t.Chdir(t.TempDir())
	terminal := false
	h.deps.IsTerminal = func(io.Writer) bool { return terminal }

	// Without a terminal, bare acred prints help and reads no configuration.
	broken := filepath.Join(t.TempDir(), "broken.yaml")
	if err := os.WriteFile(broken, []byte("bogus: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ACRED_CONFIG", broken)
	if out, _ := h.run(t, ExitOK); !strings.Contains(out, "USAGE:") {
		t.Fatalf("acred = %q", out)
	}
	h.run(t, ExitUsage, "tui")

	terminal = true
	for _, args := range [][]string{nil, {"tui"}} {
		if _, errOut := h.run(t, ExitUsage, args...); !strings.Contains(errOut, "bogus") {
			t.Fatalf("%v with a broken file = %q", args, errOut)
		}
	}
	h.run(t, ExitOK, "--help")
	t.Setenv("ACRED_CONFIG", "")
	h.run(t, ExitUsage, "--json", "tui")

	// At a terminal both open it, following the configuration file and, for tui,
	// the flags. The file names another store than the flag does, so that a flag
	// that is ignored shows.
	named := vault.PlatformStore().Name
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte("store:\n  type: "+named+"\nbrowser:\n  cdp-endpoint: http://127.0.0.1:1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ACRED_CONFIG", file)
	for _, tc := range []struct {
		args     []string
		store    string
		endpoint string
	}{
		{nil, named, "http://127.0.0.1:1"},
		{[]string{"tui"}, named, "http://127.0.0.1:1"},
		{[]string{"tui", "--store", "file", "--cdp-endpoint", "http://127.0.0.1:2"}, vault.StoreFile, "http://127.0.0.1:2"},
	} {
		stores, bindings := make(chan string, 4), make(chan string, 4)
		h.deps.OpenStore = func(o vault.Options) (vault.Store, error) {
			stores <- o.Name
			return h.store, nil
		}
		h.deps.ProbeBrowser = func(_ context.Context, b Binding) (ProbedBrowser, error) {
			bindings <- b.Endpoint.String()
			return fakeProbed{}, nil
		}
		input, keys := io.Pipe()
		h.deps.Stdin = input
		done := make(chan int, 1)
		go func() {
			done <- RunWithDeps(t.Context(), append([]string{"acred"}, tc.args...), BuildInfo{}, h.deps, io.Discard, io.Discard)
		}()
		received := func(what string, c <-chan string) string {
			select {
			case v := <-c:
				return v
			case <-time.After(10 * time.Second):
				t.Fatalf("%v: no %s", tc.args, what)
				return ""
			}
		}
		if store, endpoint := received("store read", stores), received("tabs read", bindings); store != tc.store || endpoint != tc.endpoint {
			t.Errorf("%v: store %q, browser %q", tc.args, store, endpoint)
		}
		if _, err := keys.Write([]byte("q")); err != nil {
			t.Fatal(err)
		}
		if code := <-done; code != ExitOK {
			t.Errorf("%v: exit %d", tc.args, code)
		}
		_ = keys.Close()
	}
}

// keepingBrowser is a page that keeps the password after a submit.
type keepingBrowser struct {
	*fakeBrowser
	waiting chan struct{} // closed once the fill waits for the password to leave
	once    sync.Once
	cleared atomic.Bool
}

func (b *keepingBrowser) Open(context.Context, string) (fill.Realm, error) { return b, nil }

func (b *keepingBrowser) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	switch op {
	case "left":
		b.once.Do(func() { close(b.waiting) })
		return json.RawMessage(`{"left":false}`), nil
	case "clear":
		// Long enough that an exit which does not wait is seen.
		time.Sleep(300 * time.Millisecond)
		b.cleared.Store(true)
	}
	return b.fakeBrowser.Call(ctx, op, arg)
}

type drawing struct {
	mu    sync.Mutex
	drawn bytes.Buffer
}

func (d *drawing) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.drawn.Write(p)
}

func (d *drawing) contains(text string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return strings.Contains(d.drawn.String(), text)
}

// The secret must be out of the page before acred ends, however it is stopped.
func TestTUIClearsAFillBeforeItEnds(t *testing.T) {
	for _, stop := range []string{"q", "signal", "esc", "bad paste", "read error"} {
		t.Run(stop, func(t *testing.T) {
			h := newHarness(t)
			t.Chdir(t.TempDir())
			h.add(t, "example", "https://example.com", "")
			page := &keepingBrowser{fakeBrowser: h.browser, waiting: make(chan struct{})}
			h.deps.OpenBrowser = func(context.Context, Binding) (Browser, error) { return page, nil }
			h.deps.ProbeBrowser = func(context.Context, Binding) (ProbedBrowser, error) { return fakeProbed{}, nil }
			h.deps.IsTerminal = func(io.Writer) bool { return true }
			h.prompt.noTerminal = false
			input, keys := io.Pipe()
			defer keys.Close()
			h.deps.Stdin = input
			ctx, signal := context.WithCancel(t.Context())
			defer signal()
			drawn := &drawing{}
			done := make(chan int, 1)
			go func() { done <- RunWithDeps(ctx, []string{"acred", "tui"}, BuildInfo{}, h.deps, drawn, io.Discard) }()
			await := func(what string, ok func() bool) {
				for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("no %s", what)
					}
				}
			}
			send := func(key string) {
				if _, err := keys.Write([]byte(key)); err != nil {
					t.Fatal(err)
				}
			}
			await("account", func() bool { return drawn.contains("example") })
			send("\r")
			select {
			case <-page.waiting:
			case <-time.After(10 * time.Second):
				t.Fatal("no fill")
			}
			switch stop {
			case "signal":
				signal()
			case "esc":
				send("\x1b")
				await("cleared page", page.cleared.Load)
				send("q")
			case "bad paste":
				// A paste that leaves a sequence open, then ctrl+c.
				send("\x1b[200~a\x1b]0;title\x1b[201~")
				time.Sleep(100 * time.Millisecond)
				send("\x03")
			case "read error":
				_ = keys.CloseWithError(errors.New("the terminal is gone"))
			default:
				send(stop)
			}
			select {
			case code := <-done:
				want := ExitOK
				if stop == "read error" {
					want = ExitError
				}
				if code != want || !page.cleared.Load() {
					t.Fatalf("exit %d, cleared %v", code, page.cleared.Load())
				}
			case <-time.After(10 * time.Second):
				t.Fatal("acred did not end")
			}
		})
	}
}

// newPasswordPage refuses a fill that does not list new-password.
type newPasswordPage struct{ *fakeBrowser }

func (b newPasswordPage) Open(context.Context, string) (fill.Realm, error) { return b, nil }

func (b newPasswordPage) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	raw, err := b.fakeBrowser.Call(ctx, op, arg)
	if op == "detect" && !strings.Contains(b.sent[len(b.sent)-1], "new-password") {
		return json.RawMessage(`{"code":"no_field","message":"new password",` +
			`"retry":{"only":["username","new-password"],"submit":false}}`), nil
	}
	return raw, err
}

// A person's sign-in follows the retry of a sign-up page; fields they listed are
// never traded for others.
func TestTUIFillsOnlyWhatWasListed(t *testing.T) {
	h := newHarness(t)
	t.Chdir(t.TempDir())
	h.add(t, "example", "https://example.com", "")
	h.deps.OpenBrowser = func(context.Context, Binding) (Browser, error) { return newPasswordPage{h.browser}, nil }
	client := tuiClient{deps: h.deps}

	result, err := client.Fill(t.Context(), fill.Options{Alias: "example"})
	if err != nil || strings.Join(result.Filled, ",") != "username,new-password" {
		t.Fatalf("sign-in = %+v, %v", result, err)
	}
	_, err = client.Fill(t.Context(), fill.Options{Alias: "example", Only: []string{"password"}})
	if !acrederr.IsCode(err, acrederr.NoField) {
		t.Fatalf("listed password = %v", err)
	}
}

// What the TUI is told of the tabs holds no full URL and no text of a failure.
func TestTUITabs(t *testing.T) {
	h := newHarness(t)
	binding, err := resolveBinding(t.Context(), tuiCommand(h.deps, &bytes.Buffer{}))
	if err != nil {
		t.Fatal(err)
	}
	probed := fakeProbed{product: "Chrome/159.0.8154.1", pages: []fill.Page{
		{URL: "https://ann:pw@example.com/login?password=left#in-url"}, {URL: "data:text/html,secret"},
	}}
	var failure error
	h.deps.ProbeBrowser = func(context.Context, Binding) (ProbedBrowser, error) { return probed, failure }
	client := tuiClient{deps: h.deps, binding: binding}

	// The number of a keychain failure is drawn from the message alone.
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) {
		return nil, &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "the macOS keychain failed",
			Details: map[string]any{"os_status": -50}}
	}
	broken := tuiClient{deps: h.deps, binding: binding}
	_, listed := broken.Accounts(t.Context())
	_, filled := broken.Fill(t.Context(), fill.Options{})
	for _, err := range []error{listed, filled} {
		if err == nil || err.Error() != "the macOS keychain failed (OSStatus -50)" {
			t.Fatalf("keychain failure = %v", err)
		}
	}

	found, err := client.Tabs(t.Context())
	if err != nil || found.Name != "Chrome 159" || len(found.Pages) != 2 ||
		found.Pages[0].URL != "https://example.com/login" || found.Pages[1].URL != "data:" {
		t.Fatalf("Tabs = %+v, %v", found, err)
	}
	probed.product = "<script>/1"
	if found, err := client.Tabs(t.Context()); err != nil || found.Name != "browser" {
		t.Fatalf("Tabs = %+v, %v", found, err)
	}
	failure = errors.New("text from the port")
	if _, err := client.Tabs(t.Context()); !acrederr.IsCode(err, acrederr.BrowserUnavailable) ||
		strings.Contains(err.Error(), "text from the port") {
		t.Fatalf("Tabs error = %v", err)
	}
}
