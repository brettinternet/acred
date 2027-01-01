//go:build browser

package fill_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// TestPersonCurrentPassword is where a person's fill puts the current password
// among inputs of which the site marks only that one. A password in any other
// input, which may set a new one, is a failure.
func TestPersonCurrentPassword(t *testing.T) {
	const (
		current = `<input type="password" autocomplete="current-password" data-want="` + password + `">`
		other   = `<input type="password" autocomplete="current-password">`
		open    = `<input type="password">`
		again   = `<input type="password" aria-label="Confirm password">`
		wieder  = `<input type="password" aria-label="Passwort wiederholen">`
	)
	form := func(html ...string) string { return "<form>" + strings.Join(html, "") + "</form>" }
	pages := []struct {
		name, html string
		refused    bool
	}{
		{name: "new and confirmation", html: form(current, open, again)},
		{name: "one unmarked", html: form(current, open)},
		{name: "read-only beside", html: form(current, open, `<input type="password" readonly>`)},
		{name: "two marked", html: form(other, other, open), refused: true},
		{name: "unmarked before", html: form(open, other, open), refused: true},
		{name: "confirmation next", html: form(other, again), refused: true},
		{name: "German confirmation next", html: form(other, wieder), refused: true},
		{name: "three unmarked", html: form(other, open, open, open), refused: true},
		{name: "split over two forms", html: form(other) + form(open, open), refused: true},
		{name: "sign-in beside", html: form(open) + form(other, open, open), refused: true},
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
	for _, p := range pages {
		t.Run(p.name, func(t *testing.T) {
			browser.Eval(t, id, fmt.Sprintf(`function () { document.body.innerHTML = %q }`, p.html))
			opts := fill.Options{Alias: "site", TargetID: page, Person: true}
			_, err := filler.Fill(t.Context(), opts)
			var refusal *acrederr.Error
			if !errors.As(err, &refusal) {
				t.Fatalf("sign-in = %v", err)
			}
			retry, ok := refusal.Details["retry"].(*fill.Retry)
			switch {
			case p.refused:
				if ok || refusal.Code != acrederr.AmbiguousField {
					t.Fatalf("sign-in = %v", err)
				}
			case !ok:
				t.Fatalf("no retry in %v", err)
			default:
				opts.Only, opts.Submit = retry.Only, &retry.Submit
				if _, err := filler.Fill(t.Context(), opts); err != nil {
					t.Fatal(err)
				}
			}
			// A refusal writes nothing, whatever the input would have taken.
			wrong := browser.Eval(t, id, fmt.Sprintf(`function () {
				return [...document.querySelectorAll("input")]
					.filter((el) => el.value !== (%t ? "" : el.dataset.want ?? ""))
					.map((el) => el.outerHTML + " holds " + JSON.stringify(el.value));
			}`, p.refused))
			if wrong != "[]" {
				t.Error(wrong)
			}
		})
	}
	// A list without the password takes the username as on any other form.
	t.Run("username listed alone", func(t *testing.T) {
		browser.Eval(t, id, fmt.Sprintf(`function () { document.body.innerHTML = %q }`,
			form(`<input name="username">`, other, open, open)))
		opts := fill.Options{Alias: "site", TargetID: page, Person: true, Only: []string{"username"}}
		if _, err := filler.Fill(t.Context(), opts); err != nil {
			t.Fatal(err)
		}
		got := browser.Eval(t, id, `function () { return [...document.querySelectorAll("input")].map((el) => el.value) }`)
		if want := fmt.Sprintf(`[%q,"","",""]`, username); got != want {
			t.Errorf("inputs hold %s", got)
		}
	})
}
