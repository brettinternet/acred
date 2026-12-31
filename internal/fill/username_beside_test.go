//go:build browser

package fill_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// TestUsernameBesidePassword is where the site's mark takes the username when
// signing in and with listed fields: only in a form element where it can mean
// one thing. Elsewhere the field before the password does, and an agent is not
// told to list a username that would miss the mark.
func TestUsernameBesidePassword(t *testing.T) {
	const (
		want   = ` data-want="` + username + `"`
		secret = ` data-want="` + password + `"`
		marked = `<input autocomplete="username"`
		invite = `<input type="email" name="invite"`
		pw     = `<input type="password"` + secret + `>`
		fresh  = `<input type="password" autocomplete="new-password"` + secret + `>` +
			`<input type="password" autocomplete="new-password"` + secret + `>`
		// A sign-in part whose mark is not to be taken, then a sign-up part.
		signInM = marked + `><input type="password">`
		signUp  = `<input type="email"` + want + `>` + fresh
		// The other way around.
		signIn  = `<input type="email"` + want + `>` + pw
		signUpM = marked + `><input type="password" autocomplete="new-password">`
		news    = `<input type="email" name="news" autocomplete="username">`
	)
	joining, both := []string{"username", "new-password"}, []string{"username", "password"}
	form := func(html string) string { return "<form>" + html + "</form>" }
	tests := []struct {
		name, html string
		only       []string // empty signs in
		person     bool
		retry      []string // the sign-in is refused with these to fill instead
	}{
		{name: "invite beside marked", html: form(marked + want + `>` + invite + `>` + pw)},
		{name: "invite beside marked, person", html: form(marked + want + `>` + invite + `>` + pw), person: true},
		{name: "invite beside marked, registering", html: form(marked + want + `>` + invite + `>` + fresh), only: joining},
		{name: "no form, sign-in first", html: signInM + signUp, only: joining},
		{name: "no form, sign-up first", html: signUp + signInM, only: joining},
		{name: "no form, marked sign-up first", html: signUpM + signIn, only: both},
		{name: "no form, marked sign-up last", html: signIn + signUpM, only: both},
		{name: "one form, sign-in first", html: form(signInM + signUp), only: joining},
		{name: "one form, sign-up first", html: form(signUp + signInM), only: joining},
		{name: "one form, marked sign-up first", html: form(signUpM + signIn), only: both},
		{name: "one form, marked sign-up last", html: form(signIn + signUpM), only: both},
		{name: "newsletter after", html: signIn + news},
		{name: "newsletter before", html: news + signIn},
		{name: "second mark on a password", html: form(marked + `>` + invite + want + `>` +
			`<input type="password" autocomplete="username"` + secret + `>`)},
		{name: "mark on a number", html: form(marked + ` type="number">` + invite + want + `>` + pw)},
		{name: "retry, marked", html: form(marked + `>` + invite + `>` + fresh), retry: joining},
		{
			name:  "retry, mark on a number",
			html:  form(marked + ` type="number">` + invite + `>` + fresh),
			retry: []string{"new-password"},
		},
		{
			name: "retry, mark after the current password",
			html: form(invite + `><input type="password" autocomplete="current-password">` +
				marked + `>` + fresh),
			retry: []string{"password"},
		},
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
	filler := &fill.Filler{Browser: browser.Browser, Accounts: accounts}
	for _, f := range tests {
		t.Run(f.name, func(t *testing.T) {
			browser.Eval(t, id, fmt.Sprintf(`function () { document.body.innerHTML = %q }`, f.html))
			submit := false
			_, err := filler.Fill(t.Context(), fill.Options{
				Alias: "site", TargetID: page, Only: f.only, Person: f.person, Submit: &submit,
			})
			if f.retry != nil {
				var refused *acrederr.Error
				if !errors.As(err, &refused) {
					t.Fatalf("sign-in = %v", err)
				}
				retry, ok := refused.Details["retry"].(*fill.Retry)
				if !ok || !slices.Equal(retry.Only, f.retry) {
					t.Fatalf("retry = %v, want %v", retry, f.retry)
				}
				return
			}
			if err != nil {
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
}
