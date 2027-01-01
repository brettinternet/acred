package fill

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// An account an agent may no longer use is not filled up to the write to the
// page, named or not. After it the result stands, without the name for a caller
// that did not give it. A person's fill is not concerned.
func TestAccountGoneDuringAFill(t *testing.T) {
	changes := map[string]func(*testing.T, *vault.Service, vault.AccountSummary){
		"denied": func(t *testing.T, s *vault.Service, a vault.AccountSummary) {
			if _, err := s.SetAgents(t.Context(), a, vault.AgentsDeny); err != nil {
				t.Fatal(err)
			}
		},
		"removed": func(t *testing.T, s *vault.Service, a vault.AccountSummary) {
			if err := s.Delete(t.Context(), a.Alias); err != nil {
				t.Fatal(err)
			}
		},
		"renamed": func(t *testing.T, s *vault.Service, a vault.AccountSummary) {
			if _, err := s.Rename(t.Context(), a, "moved", &totp.Queue{CacheDir: t.TempDir()}); err != nil {
				t.Fatal(err)
			}
		},
		// The name is another account's by then.
		"name reused": func(t *testing.T, s *vault.Service, a vault.AccountSummary) {
			if _, err := s.Rename(t.Context(), a, "moved", &totp.Queue{CacheDir: t.TempDir()}); err != nil {
				t.Fatal(err)
			}
			if err := s.Save(t.Context(), vault.Account{
				Alias: a.Alias, Origins: a.Origins, Password: testPassword, CreatedVia: vault.CreatedViaCLI,
			}, false); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, change := range changes {
		for _, written := range []bool{false, true} {
			// After the write the name is listed again, and is the one the fill used.
			if written && name == "name reused" {
				continue
			}
			for _, opts := range []Options{{}, {Alias: "plain"}, {Person: true}} {
				t.Run(fmt.Sprintf("%s written=%t named=%q person=%t", name, written, opts.Alias, opts.Person), func(t *testing.T) {
					fx := newFixture(t)
					accounts := fx.filler.Accounts
					if err := accounts.Delete(t.Context(), "site"); err != nil {
						t.Fatal(err)
					}
					apply := func() {
						summary, err := accounts.Lookup(t.Context(), "plain")
						if err != nil {
							t.Fatal(err)
						}
						change(t, accounts, summary)
					}
					if written {
						fx.browser.during = map[string]func(){"fill": apply}
					} else {
						// As while a command runs, after the last read of the secret.
						fx.store.after = apply
					}
					result, err := fx.filler.Fill(t.Context(), opts)
					switch {
					case !written && !opts.Person:
						if err == nil || slices.Contains(fx.browser.ops, "fill") {
							t.Fatalf("filled: %+v, %v, %v", result, fx.browser.ops, err)
						}
						// A reused name is listed, so the failure may give it.
						e, ok := errors.AsType[*acrederr.Error](err)
						if opts.Alias != "" || name == "name reused" {
							return
						}
						if !ok {
							t.Fatal(err)
						}
						data, jsonErr := json.Marshal(e.Details)
						if jsonErr != nil || strings.Contains(e.Message+string(data), "plain") {
							t.Errorf("failure = %s %s, %v", e.Message, data, jsonErr)
						}
					case err != nil:
						t.Fatal(err)
					case opts.Alias == "" && !opts.Person:
						if result.Alias != "" || result.AliasWithheld == "" || !result.Submitted {
							t.Errorf("result = %+v", result)
						}
					case result.Alias != "plain" || result.AliasWithheld != "":
						t.Errorf("result = %+v", result)
					}
				})
			}
		}
	}
}

// What is told of a failure says that the form was or may have been submitted
// only where it may have been, and not that it was not where that is not known.
// An agent that named no account and may not be told the name gets nothing of a
// store's message, which may name it.
func TestWithheldSaysWhatHappenedInThePage(t *testing.T) {
	refused := step{reply: scriptReply{Code: acrederr.NoSubmitControl, Message: "plain stayed disabled"}}
	for _, tc := range []struct {
		name, op  string
		step      step
		noSubmit  bool
		down      bool // the store cannot be read, and the account did not change
		named     bool // by the caller, and unchanged, so nothing is withheld
		code      string
		says      string
		submitted any // details.submitted
	}{
		{
			name: "disabled button", op: "submit", step: refused, code: acrederr.NoSubmitControl,
			says: "; acred did not submit the form; the secret fields were cleared", submitted: false,
		},
		{
			name: "changed field", op: "fill", step: step{reply: scriptReply{Code: acrederr.NoField}}, code: acrederr.NoField,
			says: "; acred did not submit the form; the secret fields were cleared", submitted: false,
		},
		{
			name: "fill without submit", op: "fill", step: step{hang: true}, noSubmit: true, code: acrederr.PageUnresponsive,
			says: "; acred did not submit the form; the secret fields were cleared", submitted: false,
		},
		{
			name: "no answer to the submit", op: "submit", step: step{hang: true}, code: acrederr.PageUnresponsive,
			says: "; the form may have been submitted; the values may still be in the page",
		},
		{
			name: "no answer to the submit, named", op: "submit", step: step{hang: true}, named: true,
			code: acrederr.PageUnresponsive,
			says: "; the form may have been submitted; the values may still be in the page",
		},
		{
			name: "store down", op: "submit", step: refused, down: true, code: acrederr.NoSubmitControl,
			says: "could not read the store (store_denied), so it cannot tell whether the account changed; " +
				"acred did not submit the form", submitted: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			accounts := fx.filler.Accounts
			if err := accounts.Delete(t.Context(), "site"); err != nil {
				t.Fatal(err)
			}
			fx.browser.steps[tc.op] = tc.step
			fx.browser.during = map[string]func(){tc.op: func() {
				switch {
				case tc.named:
				case tc.down:
					fx.store.down = &acrederr.Error{Code: acrederr.StoreDenied, Message: `cannot open the file of account "plain"`}
				default:
					if err := accounts.Delete(t.Context(), "plain"); err != nil {
						t.Fatal(err)
					}
				}
			}}
			submit := !tc.noSubmit
			opts := Options{Submit: &submit, Reach: " --store file"}
			if tc.named {
				opts.Alias = "plain"
			}
			_, err := fx.filler.Fill(t.Context(), opts)
			e := wantError(t, err, tc.code)
			if !strings.Contains(e.Message, tc.says) {
				t.Errorf("message = %q, want %q", e.Message, tc.says)
			}
			data, err := json.Marshal([]any{e.Message, e.Details})
			if err != nil || strings.Contains(string(data), "plain") {
				t.Errorf("failure = %s, %v", data, err)
			}
			if got, ok := e.Details["submitted"]; got != tc.submitted || ok != (tc.submitted != nil) {
				t.Errorf("submitted = %v, want %v", e.Details["submitted"], tc.submitted)
			}
			if advice := e.Details["advice"]; tc.down && advice != "run acred doctor --store file" {
				t.Errorf("advice = %v", advice)
			}
		})
	}
}

// An agent is told that the page did not take a passkey as anyone is, and that a
// key saved for an account removed meanwhile went with it.
func TestWithheldSaysWhatBecameOfAPasskey(t *testing.T) {
	for _, tc := range []struct {
		name, only, says string
		stopped          bool
	}{
		{name: "sign-in not taken", only: vault.FieldPasskey, stopped: true, says: "; the page did not take the passkey"},
		{name: "removed, page stopped waiting", only: FieldNewPasskey, stopped: true, says: "went with the account, and the site does not have it"},
		{name: "removed, answer unconfirmed", only: FieldNewPasskey, says: "went with the account; check on the site"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			page := &pageWorld{fakeBrowser: fx.browser}
			fx.filler.Browser = page
			accounts := fx.filler.Accounts
			if err := accounts.Delete(t.Context(), "site"); err != nil {
				t.Fatal(err)
			}
			opts := Options{Only: []string{tc.only}, Authorize: func(vault.AccountSummary) error { return nil }}
			if tc.only == vault.FieldPasskey {
				if _, err := fx.filler.Fill(t.Context(), Options{Only: []string{FieldNewPasskey}, Authorize: opts.Authorize}); err != nil {
					t.Fatal(err)
				}
			}
			page.gone, page.odd = tc.stopped, !tc.stopped
			page.during = func() {
				if err := accounts.Delete(t.Context(), "plain"); err != nil {
					t.Fatal(err)
				}
			}
			_, err := fx.filler.Fill(t.Context(), opts)
			e := wantError(t, err, acrederr.PasskeyRefused)
			if !strings.Contains(e.Message, tc.says) || strings.Contains(e.Message, "plain") {
				t.Errorf("message = %q, want %q", e.Message, tc.says)
			}
		})
	}
}
