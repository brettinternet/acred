package fill

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/vault"
)

func TestFillWithoutAlias(t *testing.T) {
	other := Page{ID: "P2", URL: "https://other.example/?password=" + testPassword}
	again := Page{ID: "P3", URL: "https://example.com/again?code=1"}
	site := func(id, url string) pair { return pair{Alias: "site", ID: id, URL: url} }
	plain := func(id, url string) pair { return pair{Alias: "plain", ID: id, URL: url} }

	tests := []struct {
		name   string
		one    bool // only "site" is saved
		pages  []Page
		target string
		origin string // what the target answers
		code   string // empty for success
		tabs   []Page // candidates of no_matching_account
		pairs  []pair // candidates of ambiguous_account
	}{
		{name: "one pair", one: true, pages: []Page{other, loginPage}},
		{
			name: "no pair", one: true, pages: []Page{other},
			code: acrederr.NoMatchingAccount, tabs: []Page{{ID: "P2", URL: "https://other.example/"}},
		},
		{
			name: "two accounts on one tab", pages: []Page{loginPage}, code: acrederr.AmbiguousAccount,
			pairs: []pair{plain("P1", loginPage.URL), site("P1", loginPage.URL)},
		},
		{
			name: "two tabs for one account", one: true, pages: []Page{loginPage, again}, code: acrederr.AmbiguousAccount,
			pairs: []pair{site("P1", loginPage.URL), site("P3", "https://example.com/again")},
		},
		// Only the target counts, whatever else is open. A tab target is not a page.
		{name: "target", one: true, pages: []Page{loginPage, again}, target: "T1"},
		{
			name: "target with two accounts", pages: []Page{loginPage, again}, target: "T1", code: acrederr.AmbiguousAccount,
			pairs: []pair{plain("T1", "https://example.com"), site("T1", "https://example.com")},
		},
		{
			name: "target with no account", pages: []Page{other}, target: "P2", origin: "https://other.example",
			code: acrederr.NoMatchingAccount, tabs: []Page{{ID: "P2", URL: "https://other.example/"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			if tc.one {
				if err := fx.filler.Accounts.Delete(t.Context(), "plain"); err != nil {
					t.Fatal(err)
				}
			}
			fx.browser.pages = tc.pages
			if tc.origin != "" {
				fx.browser.steps["origin"] = step{reply: scriptReply{Origin: tc.origin}}
			}
			// Only does not narrow the choice of account.
			result, err := fx.filler.Fill(t.Context(), Options{TargetID: tc.target, Only: []string{"password"}})
			if tc.code == "" {
				want := tc.target
				if want == "" {
					want = "P1"
				}
				if err != nil || result.Alias != "site" || result.Target != want {
					t.Fatalf("result = %+v, %v", result, err)
				}
				return
			}
			e := wantError(t, err, tc.code)
			switch got := e.Details["candidates"].(type) {
			case []Page:
				if !slices.Equal(got, tc.tabs) {
					t.Errorf("candidates = %v, want %v", got, tc.tabs)
				}
			case []pair:
				for i := range got {
					got[i].account = vault.AccountSummary{}
				}
				same := func(a, b pair) bool { return a.Alias == b.Alias && a.ID == b.ID && a.URL == b.URL }
				if !slices.EqualFunc(got, tc.pairs, same) {
					t.Errorf("candidates = %v, want %v", got, tc.pairs)
				}
			}
			if fx.store.n != 0 || slices.Contains(fx.browser.ops, "detect") {
				t.Errorf("secret reads = %d, ops = %v", fx.store.n, fx.browser.ops)
			}
		})
	}
}

// A field the account has no value for is refused before the secret is read or
// a code is reserved.
func TestNoValue(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		only        []string
		shown       []string // what a sign-in page shows
	}{
		{name: "listed", field: "totp", only: []string{"password", "totp"}},
		{name: "signing in", field: "password", shown: []string{"username", "password", "totp"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			alias := "plain"
			if tc.only == nil {
				alias = "cmd"
				err := fx.filler.Accounts.Save(t.Context(), vault.Account{
					Alias: alias, Origins: []string{"https://example.com"}, Username: "ann",
					TOTPCommand: "echo 123456", CreatedVia: vault.CreatedViaCLI,
				}, false)
				if err != nil {
					t.Fatal(err)
				}
				fx.browser.steps["detect"] = step{reply: scriptReply{Filled: tc.shown}}
			}
			_, err := fx.filler.Fill(t.Context(), Options{Alias: alias, Only: tc.only})
			if e := wantError(t, err, acrederr.NoValue); e.Details["field"] != tc.field {
				t.Errorf("details = %v, want field %s", e.Details, tc.field)
			}
			if fx.store.n != 0 || fx.reserved(t) || slices.Contains(fx.browser.ops, "fill") {
				t.Errorf("secret reads = %d, reserved = %v, ops = %v", fx.store.n, fx.reserved(t), fx.browser.ops)
			}
		})
	}
}

// A page that leaves while a password command runs must not spend a code.
func TestPageGoneAfterCommandsSpendsNoCode(t *testing.T) {
	fx := newFixture(t)
	fx.commands(t, "", "echo pw", "echo 123456")
	fx.browser.steps["detect"] = step{reply: scriptReply{Filled: []string{"password", "totp"}}}
	fx.browser.steps["check"] = step{err: ErrGone}
	_, err := fx.filler.Fill(t.Context(), Options{Alias: "cmd"})
	wantError(t, err, acrederr.Navigated)
	if fx.reserved(t) {
		t.Error("a code was reserved")
	}
}

// A password command that fails beside a code must not spend the code.
func TestFailedCommandSpendsNoCode(t *testing.T) {
	fx := newFixture(t)
	marker := filepath.Join(t.TempDir(), "totp-ran")
	fx.commands(t, "", "exit 1", ran(marker, "echo 123456"))
	fx.browser.steps["detect"] = step{reply: scriptReply{Filled: []string{"username", "password", "totp"}}}
	_, err := fx.filler.Fill(context.Background(), Options{Alias: "cmd"})
	wantError(t, err, acrederr.SourceFailed)
	if fx.reserved(t) || exists(marker) || slices.Contains(fx.browser.ops, "fill") {
		t.Errorf("reserved = %v, ops = %v", fx.reserved(t), fx.browser.ops)
	}
}
