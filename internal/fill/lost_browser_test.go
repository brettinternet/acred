//go:build browser

package fill_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/cdp"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// proxy passes connections on to a browser's debugging port until it is cut.
type proxy struct {
	listener net.Listener
	mu       sync.Mutex
	conns    []net.Conn
}

func newProxy(t *testing.T, to string) *proxy {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{listener: listener}
	t.Cleanup(p.cut)
	go func() {
		for {
			in, err := listener.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", to)
			if err != nil {
				_ = in.Close()
				continue
			}
			p.mu.Lock()
			p.conns = append(p.conns, in, out)
			p.mu.Unlock()
			// Either end closing closes the other, as the browser closes a
			// connection to a tab with the tab.
			go func() { _, _ = io.Copy(in, out); _ = in.Close() }()
			go func() { _, _ = io.Copy(out, in); _ = out.Close() }()
		}
	}()
	return p
}

func (p *proxy) cut() {
	_ = p.listener.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		_ = c.Close()
	}
}

// beforeOp does something once, just before an operation of the page script.
type beforeOp struct {
	fill.Browser
	op string
	do func()
}

func (b *beforeOp) Open(ctx context.Context, id string) (fill.Realm, error) {
	realm, err := b.Browser.Open(ctx, id)
	if err != nil {
		return nil, err
	}
	return beforeOpRealm{realm, b}, nil
}

type beforeOpRealm struct {
	fill.Realm
	b *beforeOp
}

func (r beforeOpRealm) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	if op == r.b.op && r.b.do != nil {
		r.b.do()
		r.b.do = nil
	}
	return r.Realm.Call(ctx, op, arg)
}

func until(t *testing.T, otherwise string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal(otherwise)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func getJSON(t *testing.T, address string, v any) {
	t.Helper()
	res, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}

// listed reports whether the debugging port still lists the target.
func listed(t *testing.T, endpoint, id string) bool {
	t.Helper()
	var targets []struct {
		ID string `json:"id"`
	}
	getJSON(t, endpoint+"/json/list", &targets)
	for _, target := range targets {
		if target.ID == id {
			return true
		}
	}
	return false
}

// A connection that is cut is told apart from a tab that closed and a page that
// navigated, over a connection to the browser and to the tab alone.
func TestConnectionLost(t *testing.T) {
	const password = "correct horse battery" // gitleaks:allow (test fixture)
	const form = `<!doctype html><form action="/done" onsubmit="return false"><input name="u" autocomplete="username">` +
		`<input type="password" name="p"><button>Sign in</button></form>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(form))
	}))
	t.Cleanup(server.Close)
	accounts := &vault.Service{Store: &vault.MemoryStore{}}
	err := accounts.Save(t.Context(), vault.Account{
		Alias: "site", Origins: []string{server.URL}, Username: "ann", Password: password, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, change, before string
		page                 bool // the endpoint is the tab's own WebSocket
		more                 bool // the browser has another tab
		extension            bool // the connection is the one to the extension
	}{
		{name: "cut", change: "cut", before: "submit"},
		{name: "cut from the tab", change: "cut", before: "submit", page: true},
		{name: "cut after the submit", change: "cut", before: "left"},
		{name: "cut from the tab after the submit", change: "cut", before: "left", page: true},
		{name: "extension cut", change: "cut", before: "submit", extension: true},
		{name: "extension cut after the submit", change: "cut", before: "left", extension: true},
		{name: "navigated", change: "navigate", before: "fill"},
		{name: "closed only tab", change: "close", before: "fill"},
		{name: "closed one of two", change: "close", before: "fill", more: true},
		{name: "closed only tab, attached to it", change: "close", before: "fill", page: true},
		{name: "closed one of two, attached to it", change: "close", before: "fill", page: true, more: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var browser chrometest.Chrome
			var reach fill.Browser // what the fill goes through
			var id, page string    // the tab, to the browser and to the fill
			var disconnect func()
			if tc.extension {
				x := chrometest.StartExtension(t, "127.0.0.1")
				browser, reach = x.Chrome, x.Client
				id, page = chrometest.Transport{Chrome: x.Chrome, Browser: x.Client}.Open(t, server.URL)
				disconnect = func() { _ = x.Client.Close() }
			} else {
				browser = chrometest.Start(t)
				// The one tab the browser started with.
				pages, err := browser.Client.Pages(t.Context())
				if err != nil || len(pages) != 1 {
					t.Fatalf("Pages = %v, %v", pages, err)
				}
				id, page = pages[0].ID, pages[0].ID
				browser.Command(t, id, "Page.navigate", map[string]any{"url": server.URL})
			}
			until(t, "the form did not load", func() bool {
				return browser.Eval(t, id, `function () { return !!document.querySelector("[name=p]") }`) == "true"
			})
			if tc.more {
				browser.OpenTab(t, server.URL+"/other")
			}

			if !tc.extension {
				port := strings.TrimPrefix(browser.HTTP, "http://")
				through := newProxy(t, port)
				path := "/devtools/page/" + id
				if !tc.page {
					var version struct {
						URL string `json:"webSocketDebuggerUrl"`
					}
					getJSON(t, browser.HTTP+"/json/version", &version)
					u, err := url.Parse(version.URL)
					if err != nil {
						t.Fatal(err)
					}
					path = u.Path
				}
				endpoint, err := cdp.ParseEndpoint("ws://" + through.listener.Addr().String() + path)
				if err != nil {
					t.Fatal(err)
				}
				client, err := cdp.Binding{Endpoint: endpoint}.Connect(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = client.Close() })
				reach, disconnect = client, through.cut
			}

			var held string
			change := map[string]func(){
				"cut": func() {
					held = browser.Eval(t, id, chrometest.Values)
					disconnect()
				},
				"navigate": func() {
					browser.Command(t, id, "Page.navigate", map[string]any{"url": server.URL + "/gone"})
				},
				"close": func() {
					res, err := http.Get(browser.HTTP + "/json/close/" + url.PathEscape(id))
					if err != nil {
						t.Fatal(err)
					}
					_ = res.Body.Close()
					until(t, "the tab is listed", func() bool { return !listed(t, browser.HTTP, id) })
				},
			}[tc.change]
			filler := &fill.Filler{Browser: &beforeOp{reach, tc.before, change}, Accounts: accounts}
			_, err := filler.Fill(t.Context(), fill.Options{Alias: "site", TargetID: page})
			if tc.change != "cut" {
				if !acrederr.IsCode(err, acrederr.Navigated) {
					t.Fatalf("Fill = %v, want %s", err, acrederr.Navigated)
				}
				return
			}
			became, submitted := "the form may have been submitted", any(nil)
			if tc.before == "left" {
				became, submitted = "the form was submitted", true
			}
			want := "; " + became + "; the values may still be in the page"
			e, ok := errors.AsType[*acrederr.Error](err)
			if !ok || e.Code != acrederr.BrowserUnavailable || !strings.HasSuffix(e.Message, want) ||
				e.Details["submitted"] != submitted {
				t.Fatalf("Fill = %v, want %s ending %q, submitted %v", err, acrederr.BrowserUnavailable, want, submitted)
			}
			// The extension's host clears the realm of a client that has gone.
			if !strings.Contains(held, password) ||
				!tc.extension && !strings.Contains(browser.Eval(t, id, chrometest.Values), password) {
				t.Error("the page does not hold the password the message warns of")
			}
		})
	}
}
