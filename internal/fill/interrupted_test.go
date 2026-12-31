//go:build browser

package fill_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// blockingLogin holds the page's thread while the password is first written, for
// as long as the server takes to answer.
const blockingLogin = `<!doctype html><form method="post" action="/done">` + creds + `<button>Sign in</button></form>
<script>document.querySelector("[name=pw]").addEventListener("input", () => {
  const request = new XMLHttpRequest();
  request.open("GET", "/block", false);
  request.send();
}, {once: true});</script>`

// copiedCode copies the code into another input, then holds the page's thread.
const copiedCode = `<!doctype html><form><input name="otp" autocomplete="one-time-code"><input name="copy"></form>
<script>document.querySelector("[name=otp]").addEventListener("input", (e) => {
  document.querySelector("[name=copy]").value = e.target.value;
  const request = new XMLHttpRequest();
  request.open("GET", "/block", false);
  request.send();
}, {once: true});</script>`

// plainLogin does not hold the page's thread by itself.
const plainLogin = `<!doctype html><form method="post" action="/done">` + creds + `<button>Sign in</button></form>`

// holdSubmit holds the page's thread just before the "submit" call reaches it,
// so that the call runs out and the clearing is queued behind it.
type holdSubmit struct {
	fill.Browser
	hold func()
}

func (b holdSubmit) Open(ctx context.Context, id string) (fill.Realm, error) {
	realm, err := b.Browser.Open(ctx, id)
	return heldRealm{realm, b.hold}, err
}

type heldRealm struct {
	fill.Realm
	hold func()
}

func (r heldRealm) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	if op == "submit" {
		r.hold()
	}
	return r.Realm.Call(ctx, op, arg)
}

// unreached cancels a fill before its "fill" call gets to the page.
type unreached struct {
	fill.Browser
	cancel context.CancelFunc
}

func (b unreached) Open(ctx context.Context, id string) (fill.Realm, error) {
	realm, err := b.Browser.Open(ctx, id)
	return unreachedRealm{realm, b.cancel}, err
}

type unreachedRealm struct {
	fill.Realm
	cancel context.CancelFunc
}

func (r unreachedRealm) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	if op == "fill" {
		r.cancel()
		return nil, ctx.Err()
	}
	return r.Realm.Call(ctx, op, arg)
}

func TestInterruptedFillClears(t *testing.T) {
	for _, transport := range chrometest.Transports {
		t.Run(transport.Name, func(t *testing.T) { testInterruptedFill(t, transport.Start) })
	}
}

func testInterruptedFill(t *testing.T, start func(*testing.T) chrometest.Transport) {
	var blocked atomic.Pointer[func()] // runs while the page waits
	var posted atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/block":
			if f := blocked.Load(); f != nil {
				(*f)()
			}
			// Past the call deadline of the case that times out.
			time.Sleep(1500 * time.Millisecond)
		case "/done":
			posted.Store(true)
		default:
			w.Header().Set("Content-Type", "text/html")
			page := blockingLogin
			switch r.URL.Path {
			case "/code":
				page = copiedCode
			case "/plain":
				page = plainLogin
			}
			_, _ = w.Write([]byte(page))
		}
	}))
	t.Cleanup(server.Close)

	config, err := totp.Parse("JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatal(err)
	}
	accounts := &vault.Service{Store: &vault.MemoryStore{}}
	err = accounts.Save(t.Context(), vault.Account{
		Alias: "site", Origins: []string{server.URL}, Username: username, Password: password,
		TOTP: &config, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	browser := start(t)

	cleared := fmt.Sprintf(`[%q,""]`, username)
	tests := []struct {
		name    string
		submit  bool
		timeout bool // the call runs out; else the caller cancels
		typed   bool // the password was typed by hand, and the fill never reaches it
		values  string
		path    string
		only    []string
	}{
		{name: "cancelled", values: cleared},
		{name: "cancelled with submit", submit: true, values: cleared},
		{name: "timed out", timeout: true, values: cleared},
		{name: "cancelled before writing", typed: true, values: `["","typed by hand"]`},
		{name: "timed out before the submit", path: "/plain", submit: true, timeout: true, values: cleared},
		{name: "copied code", path: "/code", only: []string{"totp"}, values: `["",""]`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			posted.Store(false)
			id, page := browser.Open(t, server.URL+tc.path)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			filler := &fill.Filler{
				Browser: browser.Browser, Accounts: accounts, CallTimeout: 5 * time.Second,
				Queue: &totp.Queue{CacheDir: t.TempDir(), Now: func() time.Time { return time.Unix(3_000_000, 0) }},
			}
			hook := func() { cancel() }
			if tc.timeout {
				filler.CallTimeout, hook = time.Second, func() {}
			}
			blocked.Store(&hook)
			if tc.typed {
				browser.Eval(t, id, `function () { document.querySelector("[name=pw]").value = "typed by hand"; return true; }`)
				filler.Browser = unreached{browser.Browser, cancel}
			}
			if tc.path == "/plain" {
				filler.Browser = holdSubmit{browser.Browser, func() {
					browser.Eval(t, id, `function () {
						setTimeout(() => {
							const request = new XMLHttpRequest();
							request.open("GET", "/block", false);
							request.send();
						}, 0);
						return true;
					}`)
				}}
			}
			_, err := filler.Fill(ctx, fill.Options{Alias: "site", TargetID: page, Only: tc.only, Submit: &tc.submit})
			if tc.timeout && !acrederr.IsCode(err, acrederr.PageUnresponsive) || !tc.timeout && !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v", err)
			}
			if got := browser.Eval(t, id, chrometest.Values); got != tc.values {
				t.Errorf("values = %s, want %s", got, tc.values)
			}
			if posted.Load() {
				t.Error("the form was sent")
			}
		})
	}
}
