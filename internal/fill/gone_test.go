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
