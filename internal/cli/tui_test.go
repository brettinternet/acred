package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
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
