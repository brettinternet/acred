package cli

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/vault"
)

// editing is the operations of a client that edits accounts, which asks the
// person with approve.
func (h *harness) editing(approve func(context.Context, confirm.Change) error) operations {
	g := tuiGrant
	g.edit, g.rename, g.remove, g.dropPasskey = true, true, true, true
	g.save = savePolicy{unrestricted: true}
	g.approve = approve
	return operations{h.deps, g}
}

// The page to open is where the account was saved, and stays through a change of
// the account. One on a site that the account no longer has is not opened.
func TestPageToOpen(t *testing.T) {
	h := newHarness(t)
	h.prompt.answers = []string{"ann", testPassword, ""}
	h.run(t, ExitOK, "account", "add", "github", "--site", "https://github.com/login?next=%2Fhome#top",
		"--site", "https://example.com")
	opens := func(want string) vault.AccountSummary {
		t.Helper()
		accounts := &vault.Service{Store: h.store}
		summary, err := accounts.Lookup(t.Context(), "github")
		if err != nil {
			t.Fatal(err)
		}
		if got := summary.OpenURL(); got != want {
			t.Fatalf("OpenURL = %q, want %q", got, want)
		}
		return summary
	}
	opens("https://github.com/login")

	h.run(t, ExitUsage, "account", "edit", "github", "--page", "https://evil.example/login")
	opens("https://github.com/login")
	h.run(t, ExitOK, "account", "edit", "github", "--page", "github.com/session?code=1")
	opens("https://github.com/session")
	if out, _ := h.run(t, ExitOK, "--json", "account", "list"); strings.Contains(out, "/session") {
		t.Errorf("the page is listed: %s", out)
	}
	h.run(t, ExitOK, "account", "edit", "github", "--agents", "deny")
	summary := opens("https://github.com/session")

	if _, err := h.editing(func(context.Context, confirm.Change) error { return nil }).edit(
		t.Context(), "github", summary.SavedAt, vault.Edit{
			Account: vault.Account{
				Alias: "github", Origins: []string{"https://example.com"}, CreatedVia: vault.CreatedViaCLI,
			},
			Keep: []string{vault.FieldUsername, vault.FieldPassword},
		},
	); err != nil {
		t.Fatal(err)
	}
	opens("https://example.com/")
}

// An edit of one value loses nothing else that the account holds.
func TestEditKeepsWhatItKeeps(t *testing.T) {
	for kind, open := range stores {
		t.Run(kind, func(t *testing.T) {
			h := newHarness(t)
			store := open(t, h)
			restore := h.approveSaves()
			h.prompt.answers = []string{"made-up-token"}
			h.run(t, ExitOK, "token", "add", "op-work")
			h.prompt.answers = []string{testPassword, testSeed, "4321"}
			h.run(t, ExitOK, "account", "add", "github", "--token", "OP_TOKEN=op-work", "--site", "https://example.com",
				"--site", "http://intranet.example", "--allow-http", "--agents", "confirm", "--match", "host",
				"--username-command", "echo ann", "--field", "company=initech", "--secret-field", "pin")
			restore()
			accounts := &vault.Service{Store: store}
			summary, err := accounts.Lookup(t.Context(), "github")
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := accounts.SetPasskey(t.Context(), summary, &vault.Passkey{
				RPID: "example.com", CredentialID: []byte{1}, Algorithm: -48, UserHandle: []byte{2}, PrivateKey: []byte{3},
			}); err != nil {
				t.Fatal(err)
			}
			before := whole(t, store, "github")

			// A changed password and name, with no new site.
			ops := h.editing(func(_ context.Context, change confirm.Change) error {
				if len(change.Added) != 0 || change.Alias == "github" && change.NewAlias != "work" {
					t.Errorf("change = %+v", change)
				}
				return nil
			})
			_, err = ops.edit(t.Context(), "github", before.SavedAt, vault.Edit{
				Account: vault.Account{
					Alias: "work", Origins: before.Origins, Password: testPassword + "-next", CreatedVia: vault.CreatedViaCLI,
				},
				Keep: []string{"username", "totp", "company", "pin"},
			})
			if err != nil {
				t.Fatal(err)
			}
			after := whole(t, store, "work")
			want := before
			want.Alias, want.Password, want.SavedAt = "work", testPassword+"-next", after.SavedAt
			want.Previous = []vault.PreviousPassword{{Password: testPassword, Replaced: after.SavedAt, Origins: before.Origins}}
			if !reflect.DeepEqual(after, want) {
				t.Errorf("after = %+v %v %v, want %+v %v %v", after, after.SecretValues, after.Tokens,
					want, want.SecretValues, want.Tokens)
			}
			if _, err := accounts.Lookup(t.Context(), "github"); !acrederr.IsCode(err, acrederr.UnknownAccount) {
				t.Errorf("old name: %v", err)
			}

			// What is neither given nor kept is removed, but for the passkey.
			_, err = ops.edit(t.Context(), "work", after.SavedAt, vault.Edit{
				Account: vault.Account{Alias: "work", Origins: before.Origins, CreatedVia: vault.CreatedViaCLI},
				Keep:    []string{"password"},
			})
			if err != nil {
				t.Fatal(err)
			}
			last := whole(t, store, "work")
			if last.TOTP != nil || last.UsernameCommand != "" || last.Tokens != nil || len(last.SecretValues) != 0 ||
				len(last.Values) != 0 || last.Password != testPassword+"-next" || !reflect.DeepEqual(last.Passkey, before.Passkey) {
				t.Errorf("last = %+v %v %v", last, last.Passkey, last.Tokens)
			}
		})
	}
}

// A kept secret reaches a new site only on the person's yes, and no edit or
// removal lands over an account that was saved since it was shown.
func TestEditAsksAndRefuses(t *testing.T) {
	h := newHarness(t)
	h.add(t, "github", "https://example.com", testSeed)
	before := whole(t, h.store, "github")
	added := vault.Edit{
		Account: vault.Account{
			Alias: "github", Origins: []string{"https://example.com", "https://other.example"}, CreatedVia: vault.CreatedViaCLI,
		},
		Keep: []string{"username", "password", "totp"},
	}
	unchanged := func(want vault.Account) {
		t.Helper()
		if got := whole(t, h.store, "github"); !reflect.DeepEqual(got, want) {
			t.Fatalf("the account changed: %+v", got)
		}
	}

	// Without an approve, and declined.
	if _, err := h.editing(nil).edit(t.Context(), "github", before.SavedAt, added); !acrederr.IsCode(err, acrederr.NotPermitted) {
		t.Fatalf("without approve: %v", err)
	}
	unchanged(before)
	var asked []string
	declined := h.editing(func(_ context.Context, change confirm.Change) error {
		asked = change.Added
		return errDeclined
	})
	if _, err := declined.edit(t.Context(), "github", before.SavedAt, added); !errors.Is(err, errDeclined) {
		t.Fatalf("declined: %v", err)
	}
	if !reflect.DeepEqual(asked, []string{"https://other.example"}) {
		t.Fatalf("added = %q", asked)
	}
	unchanged(before)

	// Saved again while the question is open.
	var newer vault.Account
	meanwhile := h.editing(func(context.Context, confirm.Change) error {
		h.prompt.answers = []string{"y", "ann", "made-up-newer", ""}
		h.run(t, ExitOK, "account", "add", "github", "--site", "https://example.com")
		newer = whole(t, h.store, "github")
		return nil
	})
	if _, err := meanwhile.edit(t.Context(), "github", before.SavedAt, added); !errors.Is(err, vault.ErrChanged) {
		t.Fatalf("saved while asked: %v", err)
	}
	unchanged(newer)

	// And before the save or removal was sent.
	yes := h.editing(func(context.Context, confirm.Change) error { return nil })
	if _, err := yes.edit(t.Context(), "github", before.SavedAt, added); !errors.Is(err, vault.ErrChanged) {
		t.Fatalf("stale edit: %v", err)
	}
	removal := h.editing(nil)
	removal.grant.shown = &shownAccount{&vault.AccountSummary{SavedAt: before.SavedAt, Origins: before.Origins}}
	if err := removal.remove(t.Context(), "github"); !errors.Is(err, vault.ErrChanged) {
		t.Fatalf("stale removal: %v", err)
	}
	// Adding does not replace.
	if _, err := yes.edit(t.Context(), "", newer.SavedAt, added); !errors.Is(err, vault.ErrNameTaken) {
		t.Fatalf("add of a taken name: %v", err)
	}
	unchanged(newer)
}
