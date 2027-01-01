//go:build browser

package fill_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// After the password, a code goes only into a page that asks for the code of a
// sign-in: not a card's, a postal, a class, or a gift code, nor a captcha.
func TestCodeAfterThePassword(t *testing.T) {
	form := func(inner string) string {
		return `<form method="post" action="/done">` + inner + `<button>Verify</button></form>`
	}
	boxes := `<div>` + strings.Repeat(`<input maxlength="1" inputmode="numeric" style="width:2em">`, 6) + `</div>`
	card := `<label>Card number <input name="cc"></label>`
	asks := map[string]string{
		"github": `<h1>Two-factor authentication</h1>` + form(`<input name="app_otp" autocomplete="one-time-code">`),
		"google": `<h1>2-Step Verification</h1>` + form(`<input type="tel" name="totpPin" id="totpPin" autocomplete="off" aria-label="Enter code">`),
		"aws":    `<h1>Multi-factor authentication</h1>` + form(`<label>MFA code <input name="mfacode" id="mfaCode"></label>`),
		"okta":   `<h2>Verify with Google Authenticator</h2>` + form(`<label>Enter code <input name="credentials.passcode" autocomplete="off"></label>`),
		"auth0": `<h1>Verify Your Identity</h1>` +
			form(`<label>Enter your one-time code <input name="code" inputmode="numeric" autocomplete="off"></label>`),
		"keycloak": form(`<label for="otp">One-time code</label><input id="otp" name="otp" autocomplete="off">`),
		"microsoft": `<div role="heading">Enter code</div>` + form(`<div>Enter the code from your authenticator app</div>`+
			`<input type="tel" name="otc" maxlength="8" autocomplete="off" placeholder="Code" aria-label="Enter code">`),
		"boxes":         `<h1>Two-step verification</h1>` + form(boxes),
		"security code": `<h1>Two-factor authentication</h1>` + form(`<label>Security code <input name="code"></label>`),
		"a bank":        `<h1>Your credit card account</h1>` + form(`<label>Code <input name="code" autocomplete="one-time-code"></label>`),
	}
	refuses := map[string]string{
		"card code":        form(`<label>Card verification code <input name="code"></label>`),
		"cvv by name":      `<h1>Card verification</h1>` + form(`<label>Security code <input name="cvv"></label>`),
		"human":            `<h1>Human verification</h1>` + form(`<label>Code <input name="code"></label>`),
		"captcha by name":  form(`<label>Verification code <input name="captcha_code"></label>`),
		"card":             form(card + `<label>Security code <input name="cvc" autocomplete="cc-csc"></label>`),
		"card unmarked":    `<h1>Card verification</h1>` + form(card+`<label>Security code <input name="cvc" inputmode="numeric"></label>`),
		"beside a card":    form(card + `<label>One-time code <input name="code"></label>`),
		"card alone":       form(`<label>Security code <input name="cvc" autocomplete="cc-csc" maxlength="6"></label>`),
		"postal marked":    `<h1>Address verification</h1>` + form(`<label>Code <input name="code" autocomplete="postal-code" maxlength="6"></label>`),
		"postcode":         form(`<label>Postcode <input name="postcode" maxlength="6"></label>`),
		"pin code":         form(`<label>PIN code <input name="pin_code" inputmode="numeric" maxlength="6"></label>`),
		"class":            form(`<label>Class code <input name="classcode"></label>`),
		"class six":        form(`<label>Class code <input name="classcode" maxlength="6"></label>`),
		"class numeric":    form(`<label>Class code <input name="classcode" inputmode="numeric"></label>`),
		"gift":             form(`<label>Redeem code <input name="redeem" maxlength="6"></label>`),
		"captcha":          form(`<label>Enter the code in the picture <input name="captcha_code" maxlength="6"></label>`),
		"boxes alone":      form(boxes),
		"security no word": form(`<label>Security code <input name="code" inputmode="numeric" maxlength="6"></label>`),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		page := r.URL.Query().Get("page")
		switch r.URL.Path {
		case "/":
			_, _ = w.Write([]byte(`<!doctype html><form method="post" action="/next?page=` + url.QueryEscape(page) + `">` +
				creds + `<button>Sign in</button></form>`))
		case "/next":
			_, _ = w.Write([]byte("<!doctype html>" + asks[page] + refuses[page]))
		default:
			_, _ = w.Write([]byte("<!doctype html><h1>Signed in</h1>"))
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
	browser := chrometest.Start(t)
	for _, pages := range []map[string]string{asks, refuses} {
		for page := range pages {
			t.Run(page, func(t *testing.T) {
				t.Parallel()
				id := browser.OpenTab(t, server.URL+"/?page="+url.QueryEscape(page))
				// A queue of its own, so that no page waits for the next code.
				filler := &fill.Filler{Browser: browser.Client, Accounts: accounts, Queue: &totp.Queue{CacheDir: t.TempDir()}}
				result, err := filler.Fill(t.Context(), fill.Options{Alias: "site", TargetID: id})
				if err != nil {
					t.Fatal(err)
				}
				want := asks[page] != ""
				if got := slices.Contains(result.Filled, vault.FieldTOTP); got != want || result.Ended != fill.EndedDone {
					t.Errorf("filled %v, ended %s, want a code %v", result.Filled, result.Ended, want)
				}
			})
		}
	}
}
