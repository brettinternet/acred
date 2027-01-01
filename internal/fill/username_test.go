//go:build browser

package fill_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// TestPersonUsername is which input, if any, a person's fill of a form that sets
// or changes a password takes the username into: the one the site marks for it.
// A value in any other input is a failure. An input to be filled says so in
// data-want, with the value it is to hold.
func TestPersonUsername(t *testing.T) {
	const (
		want   = ` data-want="` + username + `"`
		secret = ` data-want="` + password + `"`
		fresh  = `<input type="password" autocomplete="new-password"` + secret + `>` +
			`<input type="password" autocomplete="new-password"` + secret + `>`
		change = `<input type="password" autocomplete="current-password"` + secret + `>` +
			`<input type="password" autocomplete="new-password">` +
			`<input type="password" autocomplete="new-password">`
		marked = `<input autocomplete="username"` + want + `>`
		plain  = `<label>Email <input type="email" name="email"></label>`
	)
	forms := []struct{ name, html string }{
		{"one marked", marked + fresh},
		{"two marked", `<input autocomplete="username"><input autocomplete="username">` + fresh},
		{"marked out of sight", `<input autocomplete="username" style="position:absolute;left:-9999px">` + plain + fresh},
		{"none marked", plain + fresh},
		{"invite beside marked", `<input type="email" name="invite[email]">` + marked + fresh},
		{"change with one marked", marked + change},
		{"change with none marked", plain + change},
		{"unmarked confirmation in Spanish", marked +
			`<input type="password" autocomplete="new-password"` + secret + `>` +
			`<input type="password" aria-label="Repetir contraseña"` + secret + `>`},
		{"unmarked confirmation in a nested name", marked +
			`<input type="password" name="user[password]" autocomplete="new-password"` + secret + `>` +
			`<input type="password" name="user[password2]"` + secret + `>`},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html>"))
	}))
	t.Cleanup(server.Close)
	accounts := &vault.Service{Store: &vault.MemoryStore{}}
	if err := accounts.Save(t.Context(), vault.Account{
		Alias: "site", Origins: []string{server.URL}, Username: username, Password: password,
		CreatedVia: vault.CreatedViaCLI,
	}, false); err != nil {
		t.Fatal(err)
	}
	browser := chrometest.Transports[0].Start(t)
	id, page := browser.Open(t, server.URL)
	filler := &fill.Filler{Browser: browser.Browser, Accounts: accounts, Queue: &totp.Queue{CacheDir: t.TempDir()}}
	for _, f := range forms {
		t.Run(f.name, func(t *testing.T) {
			browser.Eval(t, id, fmt.Sprintf(`function () { document.body.innerHTML = %q }`, "<form>"+f.html+"</form>"))
			opts := fill.Options{Alias: "site", TargetID: page, Person: true}
			_, err := filler.Fill(t.Context(), opts)
			var refused *acrederr.Error
			if !errors.As(err, &refused) {
				t.Fatalf("sign-in = %v", err)
			}
			retry, ok := refused.Details["retry"].(*fill.Retry)
			if !ok {
				t.Fatalf("no retry in %v", err)
			}
			opts.Only, opts.Submit = retry.Only, &retry.Submit
			if _, err := filler.Fill(t.Context(), opts); err != nil {
				t.Fatal(err)
			}
			wrong := browser.Eval(t, id, `function () {
				return [...document.querySelectorAll("input")]
					.filter((el) => el.value !== (el.dataset.want ?? ""))
					.map((el) => el.outerHTML + " holds " + JSON.stringify(el.value));
			}`)
			if wrong != "[]" {
				t.Error(wrong)
			}
		})
	}
	// On a sign-in page, a listed username needs no mark.
	t.Run("listed on a sign-in", func(t *testing.T) {
		browser.Eval(t, id, fmt.Sprintf(`function () { document.body.innerHTML = %q }`,
			"<form>"+plain+`<input type="password" name="password"><button>Sign in</button></form>`))
		opts := fill.Options{Alias: "site", TargetID: page, Person: true, Only: []string{"username", "password"}}
		if _, err := filler.Fill(t.Context(), opts); err != nil {
			t.Fatal(err)
		}
		got := browser.Eval(t, id, `function () { return [...document.querySelectorAll("input")].map((el) => el.value) }`)
		if want := fmt.Sprintf("[%q,%q]", username, password); got != want {
			t.Errorf("inputs hold %s", got)
		}
	})
}
