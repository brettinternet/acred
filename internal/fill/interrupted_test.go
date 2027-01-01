//go:build browser

package fill_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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

// keptCode holds the page's thread as the code is written, and writes it back
// once cleared.
const keptCode = `<!doctype html><form><input name="otp" autocomplete="one-time-code"></form>
<script>const input = document.querySelector("[name=otp]");
let code = "";
input.addEventListener("input", () => {
  if (!input.value) return void setTimeout(() => input.value = code);
  if (code) return;
  code = input.value;
  const request = new XMLHttpRequest();
  request.open("GET", "/block", false);
  request.send();
});</script>`

// splitCode renders its whole form again, keeping the values, as the last box is
// written, then holds the page's thread.
var splitCode = `<!doctype html><form>` + strings.Repeat(otpBox, 6) +
	`<input name="floor"><input type="radio" value="0"><input type="hidden" value="0"></form>
<script>document.querySelectorAll("[name=d]")[5].addEventListener("input", () => {
  for (const input of document.querySelectorAll("input")) {
    const fresh = input.cloneNode();
    fresh.value = input.value;
    input.replaceWith(fresh);
  }
  const request = new XMLHttpRequest();
  request.open("GET", "/block", false);
  request.send();
}, {once: true});</script>`

// anewCode holds the page's thread as the last box is written. Once the first is
// emptied, it puts the code back in boxes rendered anew: one of them at
// /one-anew, and all, hidden, at /hidden-anew.
var anewCode = `<!doctype html><form>` + strings.Repeat(otpBox, 6) + `</form>
<script>const boxes = [...document.querySelectorAll("[name=d]")];
let code;
boxes[5].addEventListener("input", () => {
  if (code) return;
  code = boxes.map((box) => box.value);
  const request = new XMLHttpRequest();
  request.open("GET", "/block", false);
  request.send();
});
boxes[0].addEventListener("input", () => {
  if (boxes[0].value) return;
  setTimeout(() => boxes.forEach((box, i) => {
    const hidden = location.pathname === "/hidden-anew";
    if (!hidden && i !== 2) return void (box.value = code[i]);
    const fresh = box.cloneNode();
    fresh.value = code[i];
    if (hidden) fresh.style.display = "none";
    box.replaceWith(fresh);
  }));
});</script>`

// sendsLater holds the page's thread as the password is written, and only then
// reads the form and sends it, with no submit event.
const sendsLater = `<!doctype html><form method="post" action="/done">` + creds + `<button>Sign in</button></form>
<script>document.querySelector("[name=pw]").addEventListener("input", (e) => {
  const request = new XMLHttpRequest();
  request.open("GET", "/block", false);
  request.send();
  setTimeout(() => fetch("/done", {method: "POST", body: new URLSearchParams(new FormData(e.target.form))}), 100);
}, {once: true});</script>`

// sendsItself submits by itself as the password is written, and does the same.
const sendsItself = `<!doctype html><form method="post" action="/done">` + creds + `</form>
<script>document.querySelector("form").addEventListener("submit", (e) => {
  e.preventDefault();
  const request = new XMLHttpRequest();
  request.open("GET", "/block", false);
  request.send();
  setTimeout(() => fetch("/done", {method: "POST", body: new URLSearchParams(new FormData(e.target))}), 100);
});
document.querySelector("[name=pw]").addEventListener("input", () =>
  document.querySelector("form").requestSubmit(), {once: true});</script>`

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
	var posted atomic.Pointer[string]  // the password sent
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/block":
			if f := blocked.Load(); f != nil {
				(*f)()
			}
			// Past the call deadline of the case that times out.
			time.Sleep(1500 * time.Millisecond)
		case "/done":
			sent := r.PostFormValue("pw")
			posted.Store(&sent)
		default:
			w.Header().Set("Content-Type", "text/html")
			page := blockingLogin
			switch r.URL.Path {
			case "/code":
				page = copiedCode
			case "/kept":
				page = keptCode
			case "/one-anew", "/hidden-anew":
				page = anewCode
			case "/plain":
				page = plainLogin
			case "/split":
				page = splitCode
			case "/later":
				page = sendsLater
			case "/itself":
				page = sendsItself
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

	// The native host clears for a client that is gone, and its clearing must win
	// over a fill that gets to the page after it.
	t.Run("cleared before the fill arrives", func(t *testing.T) {
		id, page := browser.Open(t, server.URL+"/plain")
		realm, err := browser.Browser.Open(t.Context(), page)
		if err != nil {
			t.Fatal(err)
		}
		defer realm.Close()
		args := map[string]any{
			"have": []string{"username", "password"}, "digits": 6, "username": username, "password": password,
		}
		var reply json.RawMessage
		for _, op := range []string{"detect", "clear", "fill"} {
			if reply, err = realm.Call(t.Context(), op, args); err != nil {
				t.Fatalf("%s: %v", op, err)
			}
		}
		if !strings.Contains(string(reply), acrederr.NoField) {
			t.Errorf("fill = %s, want a refusal", reply)
		}
		if got := browser.Eval(t, id, chrometest.Values); got != `["",""]` {
			t.Errorf("values = %s", got)
		}
	})

	cleared := fmt.Sprintf(`[%q,""]`, username)
	digits, err := json.Marshal(strings.Split(config.Code(time.Unix(3_000_000, 0)), ""))
	if err != nil {
		t.Fatal(err)
	}
	kept := fmt.Sprintf(`[%q,%q]`, username, password)
	tests := []struct {
		name    string
		submit  bool
		timeout bool // the call runs out; else the caller cancels
		typed   bool // the password was typed by hand, and the fill never reaches it
		values  string
		path    string
		only    []string
		sends   bool // the page still sends the password
		kept    bool // the page writes the code back
	}{
		{name: "cancelled", values: cleared},
		{name: "cancelled with submit", submit: true, values: cleared},
		{name: "timed out", timeout: true, values: cleared},
		{name: "cancelled before writing", typed: true, values: `["","typed by hand"]`},
		{name: "cancelled before the submit", path: "/plain", submit: true, values: cleared},
		{name: "split code in a form rendered again", path: "/split", only: []string{"totp"}, values: `["","","","","","","0","0","0"]`},
		{name: "page sends after it was blocked", path: "/later", submit: true, timeout: true, sends: true, values: kept},
		{name: "page submits itself, without submit", path: "/itself", timeout: true, sends: true, values: kept},
		{name: "code written back", path: "/kept", only: []string{"totp"}, timeout: true, kept: true,
			values: fmt.Sprintf(`[%q]`, config.Code(time.Unix(3_000_000, 0)))},
		{name: "split code put back with a box rendered anew", path: "/one-anew", only: []string{"totp"}, timeout: true,
			kept: true, values: string(digits)},
		{name: "split code put back in hidden new boxes", path: "/hidden-anew", only: []string{"totp"}, timeout: true,
			kept: true, values: string(digits)},
		{name: "copied code", path: "/code", only: []string{"totp"}, values: `["",""]`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			posted.Store(nil)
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
			if tc.path == "/split" {
				browser.Eval(t, id, `function () { document.querySelector("[name=floor]").value = "0"; return true; }`)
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
			says := "the secret fields were cleared"
			if tc.sends || tc.kept {
				says = "the values may still be in the page"
			}
			if tc.timeout && !strings.HasSuffix(err.Error(), "; "+says) {
				t.Errorf("error = %v, want it to say %s", err, says)
			}
			if !tc.sends {
				if posted.Load() != nil {
					t.Error("the form was sent")
				}
				return
			}
			for deadline := time.Now().Add(10 * time.Second); posted.Load() == nil; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the form was not sent")
				}
			}
			if got := *posted.Load(); got != password {
				t.Errorf("sent password %q", got)
			}
		})
	}
}
