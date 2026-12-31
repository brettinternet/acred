package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/cdp"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// listOnlyStore fails the test if doctor does anything but list.
type listOnlyStore struct {
	vault.Store // nil, so every other method panics
	t           *testing.T
	err         error
}

func (s listOnlyStore) List(context.Context) ([]vault.Record, error) { return nil, s.err }

func (s listOnlyStore) Get(context.Context, string) ([]byte, []byte, error) {
	s.t.Error("doctor read a secret")
	return nil, nil, errors.New("read a secret")
}

type fakeProbed struct {
	product string
	err     error
	pages   []fill.Page
}

func (b fakeProbed) Product(context.Context) (string, error)    { return b.product, b.err }
func (b fakeProbed) Pages(context.Context) ([]fill.Page, error) { return b.pages, nil }
func (b fakeProbed) Close() error                               { return nil }

// doctorHarness runs doctor in an empty directory, probing real profiles and
// endpoints.
func doctorHarness(t *testing.T) *harness {
	h := newHarness(t)
	t.Chdir(t.TempDir())
	h.deps.ProbeBrowser = probeBrowser
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return listOnlyStore{t: t}, nil }
	return h
}

func (h *harness) doctor(t *testing.T, wantCode int, args ...string) (store, browser check) {
	t.Helper()
	out, errOut := h.run(t, wantCode, append([]string{"--json", "doctor"}, args...)...)
	var report struct{ Checks []check }
	// One document and nothing else.
	if err := json.Unmarshal([]byte(out), &report); err != nil || errOut != "" ||
		len(report.Checks) != 3 || report.Checks[0].Name != "config" || report.Checks[0].Status != statusOK ||
		report.Checks[1].Name != "store" || report.Checks[2].Name != "browser" {
		t.Fatalf("doctor = %q %q (%v)", out, errOut, err)
	}
	if len(h.bound) != 0 {
		t.Fatalf("doctor opened a browser for filling: %v", h.bound)
	}
	return report.Checks[1], report.Checks[2]
}

func checkFailed(t *testing.T, c check, code, fix string) {
	t.Helper()
	if c.Status != statusFail || c.Code != code || !strings.Contains(c.Fix, fix) {
		t.Fatalf("%s = %+v, want %s with a fix naming %q", c.Name, c, code, fix)
	}
}

func TestDoctorStoreCauses(t *testing.T) {
	for _, tc := range []struct {
		cause error
		code  string
		fix   string
	}{
		{vault.ErrUnsigned, acrederr.StoreUnavailable, "task cli:build"},
		{vault.ErrNoKeychain, acrederr.StoreUnavailable, "desktop"},
		{vault.ErrLocked, acrederr.StoreUnavailable, "desktop"},
		{vault.ErrAccessDenied, acrederr.StoreDenied, "desktop"},
		{vault.ErrNoBus, acrederr.StoreUnavailable, "dbus-run-session"},
		{vault.ErrNoProvider, acrederr.StoreUnavailable, "gnome-keyring-daemon --start"},
		{vault.ErrNoCollection, acrederr.StoreUnavailable, "set it as the default"},
		{vault.ErrNotUnlocked, acrederr.StoreDenied, "--unlock"},
	} {
		t.Run(tc.cause.Error(), func(t *testing.T) {
			h := doctorHarness(t)
			failure := &acrederr.Error{Code: tc.code, Message: "no store", Err: tc.cause}
			// A store fails to open or to list.
			for _, open := range []func(vault.Options) (vault.Store, error){
				func(vault.Options) (vault.Store, error) { return nil, failure },
				func(vault.Options) (vault.Store, error) { return listOnlyStore{t: t, err: failure}, nil },
			} {
				h.deps.OpenStore = open
				store, _ := h.doctor(t, ExitError)
				checkFailed(t, store, tc.code, tc.fix)
			}
		})
	}
}

// closedPort is a loopback port with nothing listening.
func closedPort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func TestDoctorBrowserCauses(t *testing.T) {
	write := func(t *testing.T, name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	activePort := filepath.Join(".acred", "profile", "DevToolsActivePort")
	port := closedPort(t)
	for _, tc := range []struct {
		name, message, fix string
		setup              func(t *testing.T)
		args               []string
	}{
		{name: "no directory", message: "no profile directory", fix: "--remote-debugging-port=0"},
		// The fix is pasted into a shell.
		{name: "quoted path", message: "no profile directory", fix: `it'\''s $(here)' --remote-debugging-port=0`,
			args: []string{"--user-data-dir", "it's $(here)"}},
		{name: "broken link", message: "not a directory", fix: "choose another directory", setup: func(t *testing.T) {
			if err := os.Symlink("gone", "link"); err != nil {
				t.Fatal(err)
			}
		}, args: []string{"--user-data-dir", "link"}},
		{name: "no port file", message: "no DevToolsActivePort", fix: "quit any browser", setup: func(t *testing.T) {
			write(t, filepath.Join(".acred", "profile", "Local State"), "{}")
		}},
		{name: "bad port file", message: "cannot be read", fix: "quit any browser", setup: func(t *testing.T) {
			write(t, activePort, "half")
		}},
		{name: "browser gone", message: "nothing listens", fix: "--remote-debugging-port=0", setup: func(t *testing.T) {
			write(t, activePort, port+"\n/devtools/browser/abc\n")
		}},
		{name: "refused", message: "refused", fix: "--remote-debugging-port=" + port,
			args: []string{"--cdp-endpoint", "http://127.0.0.1:" + port + "/?token=" + testPassword}},
		{name: "refused WebSocket", message: "refused", fix: "then set --cdp-endpoint to http://127.0.0.1:" + port,
			args: []string{"--cdp-endpoint", "ws://localhost:" + port + "/devtools/browser/abc"}},
		{name: "not loopback", message: "not loopback", fix: "--cdp-endpoint to a loopback endpoint",
			args: []string{"--cdp-endpoint", "http://192.0.2.1:9222"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := doctorHarness(t)
			if tc.setup != nil {
				tc.setup(t)
			}
			store, browser := h.doctor(t, ExitError, tc.args...)
			checkFailed(t, browser, acrederr.BrowserUnavailable, tc.fix)
			if store.Status != statusOK || !strings.Contains(browser.Message, tc.message) {
				t.Fatalf("store = %+v, browser = %+v", store, browser)
			}
			if _, err := os.Stat(filepath.Join(".acred", ".gitignore")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("doctor wrote into .acred: %v", err)
			}
		})
	}
}

func TestDoctorReport(t *testing.T) {
	h := doctorHarness(t)
	var probed []cdp.Binding
	browser := fakeProbed{
		product: "Chrome/1.2",
		pages:   []fill.Page{{ID: "P1", URL: "https://private.example/reset?token=abc"}},
	}
	h.deps.ProbeBrowser = func(_ context.Context, b cdp.Binding) (ProbedBrowser, error) {
		probed = append(probed, b)
		return browser, nil
	}

	t.Setenv("ACRED_USER_DATA_DIR", "from-variable")
	_, got := h.doctor(t, ExitOK)
	if len(probed) != 1 || !strings.HasSuffix(probed[0].Profile.Dir, "from-variable") {
		t.Fatalf("probed %v", probed)
	}
	if got.Status != statusOK || got.Details["selected_by"] != "variable" || got.Details["setting"] != "ACRED_USER_DATA_DIR" ||
		got.Details["product"] != "Chrome" || got.Details["version"] != "1.2" ||
		got.Details["pages"] != 1.0 {
		t.Fatalf("browser = %+v", got)
	}
	out, _ := h.run(t, ExitOK, "doctor", "--user-data-dir", "from-flag")
	if strings.Contains(out, "private.example") || !strings.Contains(out, "from-flag (--user-data-dir): Chrome") || !strings.HasPrefix(out, "ok ") {
		t.Fatalf("human = %q", out)
	}

	// No page reaches the JSON either.
	out, _ = h.run(t, ExitOK, "--json", "doctor")
	if strings.Contains(out, "private.example") {
		t.Fatalf("json = %q", out)
	}

	// Only the shape a browser uses is repeated, since a listener can echo the
	// request it was sent.
	for _, hostile := range []string{
		"Chrome/GET /json/version?token=abc", "Chrome\x1b[2J/1.2", "Chrome/1.2\n", strings.Repeat("a", 33) + "/1",
	} {
		browser = fakeProbed{product: hostile}
		if _, got = h.doctor(t, ExitOK); got.Status != statusWarn || got.Details["product"] != nil || strings.Contains(got.Message, "token") {
			t.Fatalf("%q = %+v", hostile, got)
		}
	}

	// The text of a failed connection can echo what the listener was sent.
	working := h.deps.ProbeBrowser
	h.deps.ProbeBrowser = func(context.Context, cdp.Binding) (ProbedBrowser, error) {
		return nil, errors.New("answered " + testPassword) // run fails on it
	}
	_, got = h.doctor(t, ExitError)
	checkFailed(t, got, acrederr.BrowserUnavailable, "remote-debugging-port")
	h.deps.ProbeBrowser = working

	// A warning is not a failure.
	browser = fakeProbed{err: errors.New("no such method " + testPassword)} // run fails on it
	if _, got = h.doctor(t, ExitOK); got.Status != statusWarn {
		t.Fatalf("browser = %+v", got)
	}

	// A bad command line reaches neither the store nor a browser.
	probed = nil
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { t.Error("opened the store"); return nil, errors.New("no") }
	h.run(t, ExitUsage, "doctor", "--cdp-endpoint", "not a url")
	h.run(t, ExitUsage, "doctor", "extra")
	if len(probed) != 0 {
		t.Fatalf("probed %v", probed)
	}
}

// A listing alone would pass an account whose metadata no longer reads.
func TestDoctorUnreadableAccount(t *testing.T) {
	h := doctorHarness(t)
	h.deps.OpenStore = vault.Open
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	key, dir := filepath.Join(root, "key"), filepath.Join(root, "vault")
	t.Setenv(storeEnv, vault.StoreFile)
	t.Setenv(storePathEnv, dir)
	t.Setenv(storeKeyEnv, key)
	if err := os.WriteFile(key, []byte(base64.StdEncoding.EncodeToString(make([]byte, 32))), 0o600); err != nil {
		t.Fatal(err)
	}
	h.add(t, "site", "https://example.com", "")
	entries, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %v (%v)", entries, err)
	}
	data, err := os.ReadFile(entries[0])
	if err != nil {
		t.Fatal(err)
	}
	// The same length, so the file still parses.
	broken := bytes.Replace(data, []byte(`{"`), []byte(`["`), 1)
	if err := os.WriteFile(entries[0], broken, 0o600); err != nil {
		t.Fatal(err)
	}
	h.bound = nil
	store, _ := h.doctor(t, ExitError)
	checkFailed(t, store, acrederr.StoreDenied, "delete "+entries[0])
}
