//go:build browser

// Opening an account's page from the terminal UI, and signing in there.
package e2e_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/cli"
	"github.com/brettinternet/acred/internal/vault"
)

// saveOpening saves the account of the test application with a page to open.
func saveOpening(t *testing.T, e *env, page string, sites ...string) {
	t.Helper()
	store, err := e.deps.OpenStore(vault.Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = (&vault.Service{Store: store}).Save(t.Context(), vault.Account{
		Alias: alias, Origins: sites, Username: username, Password: password, TOTP: &e.totp,
		Page: page, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
}

// Enter opens the page of an account that no tab fits, and signs in there, but
// not where the page leads to another site.
func TestTUIOpensAndSignsIn(t *testing.T) {
	for _, transport := range chrometest.Transports {
		start := func(t *testing.T, page func(e *env) (string, []string)) (*env, *drawing, func(...string)) {
			t.Helper()
			e := newEnv(t)
			t.Chdir(t.TempDir())
			address, sites := page(e)
			saveOpening(t, e, address, sites...)
			browser := transport.Start(t)
			t.Setenv(browser.Env, browser.Value)
			drawn, press, _ := startTUI(t, e)
			eventually(t, "the account", func() bool { return strings.Contains(drawn.text(), alias) })
			return e, drawn, press
		}
		said := func(t *testing.T, drawn *drawing, text string) {
			t.Helper()
			defer func() {
				if t.Failed() {
					t.Log(drawn.text())
				}
			}()
			// Drawn a cell at a time, so that only words stay together. A form is
			// looked for longer than eventually waits.
			end := time.Now().Add(30 * time.Second)
			for !strings.Contains(strings.ReplaceAll(drawn.text(), " ", ""), strings.ReplaceAll(text, " ", "")) {
				if time.Now().After(end) {
					t.Fatalf("never drew %q", text)
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
		t.Run(transport.Name+" signs in", func(t *testing.T) {
			e, _, press := start(t, func(e *env) (string, []string) {
				return e.approved + "/login?next=dropped#too", []string{e.approved}
			})
			press("f")
			eventually(t, "the password", func() bool { return len(accepted(e.app, "/login")) == 1 })
			eventually(t, "the code", func() bool { return len(accepted(e.app, "/totp")) == 1 })
		})
		// The one tab of the account has no sign-in form, and is left as it is.
		t.Run(transport.Name+" from a tab without a form", func(t *testing.T) {
			e := newEnv(t)
			t.Chdir(t.TempDir())
			saveOpening(t, e, e.approved+"/login", e.approved)
			browser := transport.Start(t)
			t.Setenv(browser.Env, browser.Value)
			tab, _ := browser.Open(t, e.approved+"/")
			drawn, press, _ := startTUI(t, e)
			eventually(t, "the tab in the list", func() bool { return strings.Contains(drawn.text(), "Open in Chrom") })
			press("f")
			eventually(t, "the password", func() bool { return len(accepted(e.app, "/login")) == 1 })
			eventually(t, "the code", func() bool { return len(accepted(e.app, "/totp")) == 1 })
			if at := browser.Eval(t, tab, `function () { return location.pathname }`); at != `"/"` {
				t.Errorf("the tab went to %s", at)
			}
		})
		t.Run(transport.Name+" another site", func(t *testing.T) {
			e, drawn, press := start(t, func(e *env) (string, []string) {
				away := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					http.Redirect(w, r, e.unapproved+"/login", http.StatusFound)
				}))
				t.Cleanup(away.Close)
				return away.URL + "/gone", []string{away.URL}
			})
			press("f")
			said(t, drawn, acrederr.OriginNotAllowed)
			if posts := e.app.Posts(); len(posts) != 0 {
				t.Errorf("the application received %d posts", len(posts))
			}
		})
		// A form in a frame of the account's other site is a form of the page.
		t.Run(transport.Name+" frame", func(t *testing.T) {
			var f *framed
			var around string
			record := &activity.Log{Path: filepath.Join(t.TempDir(), "activity.jsonl")}
			_, _, press := start(t, func(e *env) (string, []string) {
				f = newFramed(t)
				site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/html")
					_, _ = io.WriteString(w, `<!doctype html><iframe src="`+f.cross+`/signin"></iframe>`)
				}))
				t.Cleanup(site.Close)
				around, e.deps.Activity = site.URL, record
				return around + "/login", []string{around, f.cross}
			})
			press("f")
			eventually(t, "both steps", func() bool {
				return slices.Equal(f.received(), []string{"/code", "/done"})
			})
			eventually(t, "the frame in the record", func() bool {
				entries, err := record.Entries()
				return err == nil && len(entries) == 1 && entries[0].Origin == around && entries[0].Frame == f.cross
			})
		})
		// An error page is not one that something was sent to.
		if transport.Name == "extension" {
			t.Run(transport.Name+" site down", func(t *testing.T) {
				_, drawn, press := start(t, func(*env) (string, []string) {
					closed := httptest.NewServer(http.NotFoundHandler())
					closed.Close()
					return "", []string{closed.URL}
				})
				press("f")
				said(t, drawn, "the page did not load")
			})
		}
		// The page script, the wait for a form, and the keys are the same over any
		// transport.
		if transport.Name != "cdp" {
			continue
		}
		// f again while the page is looked at opens no second tab, and quitting
		// leaves the one.
		t.Run(transport.Name+" again, then quit", func(t *testing.T) {
			var browser chrometest.Chrome
			e := newEnv(t)
			t.Chdir(t.TempDir())
			saveOpening(t, e, e.approved+"/", e.approved)
			started := transport.Start(t)
			browser = started.Chrome
			t.Setenv(started.Env, started.Value)
			drawn, press, exit := startTUI(t, e)
			eventually(t, "the account", func() bool { return strings.Contains(drawn.text(), alias) })
			tabs := func() (n int) {
				pages, err := browser.Client.Pages(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				for _, p := range pages {
					if strings.HasPrefix(p.URL, e.approved) {
						n++
					}
				}
				return n
			}
			press("f")
			press("f")
			said(t, drawn, "Looking for a form")
			press("f")
			press("q")
			exit()
			if n := tabs(); n != 1 {
				t.Errorf("%d tabs of the page", n)
			}
		})
		t.Run(transport.Name+" newsletter", func(t *testing.T) {
			posted := make(chan string, 1)
			var address string
			_, drawn, press := start(t, func(*env) (string, []string) {
				site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodPost {
						posted <- r.URL.Path
					}
					w.Header().Set("Content-Type", "text/html")
					_, _ = io.WriteString(w, `<form method="post" action="/subscribe">`+
						`<input name="email" type="email"><button>Subscribe</button></form>`)
				}))
				t.Cleanup(site.Close)
				address = strings.TrimPrefix(site.URL, "http://")
				return "", []string{site.URL}
			})
			press("f")
			said(t, drawn, "Opened "+address+" · no sign-in form there")
			if len(posted) != 0 {
				t.Error("the newsletter form was sent")
			}
		})
		t.Run(transport.Name+" no form", func(t *testing.T) {
			e, drawn, press := start(t, func(e *env) (string, []string) {
				return e.approved + "/", []string{e.approved}
			})
			press("f")
			host, err := url.Parse(e.approved)
			if err != nil {
				t.Fatal(err)
			}
			said(t, drawn, "Opened "+host.Host+" · no sign-in form there")
			if posts := e.app.Posts(); len(posts) != 0 {
				t.Errorf("the application received %d posts", len(posts))
			}
		})
	}
}

// With the extension's browser not running, f starts it on the page and
// signs in once the extension has connected.
func TestTUIStartsTheBrowser(t *testing.T) {
	e := newEnv(t)
	t.Chdir(t.TempDir())
	launch := chrometest.PrepareWithoutDebugging(t, "127.0.0.1")
	store, err := vault.Open(chrometest.HostStore())
	if err != nil {
		t.Fatal(err)
	}
	e.deps.OpenStore = func(vault.Options) (vault.Store, error) { return store, nil }
	saveOpening(t, e, e.approved+"/login", e.approved)
	t.Setenv("ACRED_EXTENSION", chrometest.Instance)
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")

	input, keys := io.Pipe()
	deps := cli.DefaultDependencies(input, io.Discard)
	deps.OpenStore, deps.Queue = e.deps.OpenStore, e.deps.Queue
	deps.Prompter = unasked{}
	deps.IsTerminal = func(io.Writer) bool { return true }
	deps.OpenURL = func(_ context.Context, address string) error {
		launch(address)
		return nil
	}
	drawn := &drawing{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan int, 1)
	go func() { done <- cli.RunWithDeps(ctx, []string{"acred"}, cli.BuildInfo{}, deps, drawn, io.Discard) }()
	t.Cleanup(func() {
		cancel()
		<-done
		_ = keys.Close()
	})
	eventually(t, "the account", func() bool { return strings.Contains(drawn.text(), alias) })
	if _, err := keys.Write([]byte("f")); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if t.Failed() {
			t.Log(drawn.text())
		}
	}()
	eventually(t, "the password", func() bool { return len(accepted(e.app, "/login")) == 1 })
	eventually(t, "the code", func() bool { return len(accepted(e.app, "/totp")) == 1 })
}
