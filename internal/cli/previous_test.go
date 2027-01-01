package cli

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/tui"
	"github.com/brettinternet/acred/internal/vault"
)

// Every way of replacing a password keeps the old one, and no agent, list, or
// --json output says that there is one.
func TestPreviousPasswordsStayFromAgents(t *testing.T) {
	const old = "first-made-up-password" // gitleaks:allow (made up)
	h := newHarness(t)
	h.prompt.answers = []string{"ann", old, ""}
	h.run(t, ExitOK, "account", "add", "site", "--site", "https://example.com")
	previous := func() (passwords []string) {
		t.Helper()
		accounts := &vault.Service{Store: h.store}
		summary, err := accounts.Lookup(t.Context(), "site")
		if err != nil {
			t.Fatal(err)
		}
		account, err := accounts.Reveal(t.Context(), summary)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range account.Previous {
			passwords = append(passwords, p.Password)
		}
		return passwords
	}
	h.prompt.answers = []string{"y", "ann", testPassword, ""}
	h.run(t, ExitOK, "account", "add", "site", "--site", "https://example.com")
	if !slices.Equal(previous(), []string{old}) {
		t.Fatalf("after account add: %d kept", len(previous()))
	}

	s := serveMCP(t, h.deps, "--allow-save", "*", "--allow-overwrite")
	said := s.call(t, false, "save_account", map[string]any{
		"alias": "site", "origins": []string{"https://example.com"}, "password": "third-made-up", // gitleaks:allow (made up)
	})
	if !slices.Equal(previous(), []string{testPassword, old}) {
		t.Fatalf("after save_account: %d kept", len(previous()))
	}
	said += s.call(t, false, "list_accounts", nil)
	out, _ := h.run(t, ExitOK, "--json", "account", "list")
	said += out
	out, _ = h.run(t, ExitOK, "--json", "activity")
	said += out
	for _, hidden := range []string{old, "previous", "replaced"} {
		if strings.Contains(said, hidden) {
			t.Errorf("an agent is told %q: %s", hidden, said)
		}
	}
}

// The popup's form keeps the old password. One is shown and copied as the
// password is, and put back with an approval that names a site gained since.
func TestExtensionPreviousPasswords(t *testing.T) {
	h := startBrowserHost(t, "", true)
	h.keep("work", "kept-password")
	args := h.replacing("work")
	delete(args, "username")
	args["origins"] = []string{"https://bank.example", "https://new.example"}
	id := h.send("save", args)
	h.question().answer <- true
	h.wants(id, "")

	viewed := h.viewed("work")
	if len(viewed.Previous) != 1 {
		t.Fatalf("view = %+v", viewed)
	}
	of := map[string]any{
		"alias": "work", "field": "password", "saved_at": viewed.SavedAt, "replaced_at": viewed.Previous[0],
	}
	for _, op := range []string{confirm.Show, confirm.Copy} {
		id = h.send(op, of)
		q := h.question()
		want := confirm.Change{Operation: op, Alias: "work", Field: "password", Previous: true}
		if q.change.Operation != want.Operation || q.change.Field != want.Field || !q.change.Previous {
			t.Fatalf("asked %+v", q.change)
		}
		q.answer <- op == confirm.Copy
		if op == confirm.Show {
			h.wants(id, "not_permitted")
		} else {
			h.wants(id, "")
		}
	}
	if h.board.holds() != "kept-password" {
		t.Fatal("the previous password was not copied")
	}

	use := map[string]any{"alias": "work", "saved_at": viewed.SavedAt, "replaced_at": viewed.Previous[0]}
	id = h.send("use", use)
	q := h.question()
	if !slices.Equal(q.change.Added, []string{"https://new.example"}) ||
		!slices.Equal(q.change.Changed, []string{"password"}) {
		t.Fatalf("asked %+v", q.change)
	}
	q.answer <- false
	h.wants(id, "not_permitted")
	if h.account("work").Password != fakePassword {
		t.Fatal("put back without approval")
	}
	id = h.send("use", use)
	h.question().answer <- true
	h.wants(id, "")
	after := h.account("work")
	if after.Password != "kept-password" || after.TOTP == nil ||
		len(after.Previous) != 1 || after.Previous[0].Password != fakePassword {
		t.Fatalf("after = %+v", after)
	}
}

// The terminal UI's form keeps the old password, and puts one back after it asks
// about a site gained since.
func TestTUIPreviousPasswords(t *testing.T) {
	h := newHarness(t)
	h.add(t, "site", "https://example.com", "")
	client := tuiClient{deps: h.deps, reveals: revealAllow}
	shown := func() (time.Time, []tui.Value) {
		t.Helper()
		summary, err := (&vault.Service{Store: h.store}).Lookup(t.Context(), "site")
		if err != nil {
			t.Fatal(err)
		}
		values, _, err := client.View(t.Context(), "site")
		if err != nil {
			t.Fatal(err)
		}
		return summary.SavedAt, values
	}
	savedAt, _ := shown()
	yes := func(context.Context, string) (bool, error) { return true, nil }
	if _, err := client.Save(t.Context(), tui.Form{
		Alias: "site", SavedAt: savedAt, Name: "site",
		Sites:    []tui.SiteInput{{Text: "https://example.com"}, {Text: "https://new.example"}},
		Username: tui.Input{Keep: true}, Password: tui.Input{Text: "next-made-up"}, Agents: vault.AgentsAllow,
	}, yes); err != nil {
		t.Fatal(err)
	}
	savedAt, values := shown()
	if len(values) != 3 || values[2].Previous.IsZero() || values[2].Name != vault.FieldPassword {
		t.Fatalf("values = %+v", values)
	}
	got, err := client.Reveal(t.Context(), "site", "password", values[2].Previous, false)
	if err != nil || got.Value != testPassword {
		t.Fatalf("copy = %v", err)
	}
	var asked string
	err = client.UseAgain(t.Context(), "site", savedAt, values[2].Previous, func(_ context.Context, q string) (bool, error) {
		asked = q
		return false, nil
	})
	if err == nil || asked != "Also fill site on https://new.example?" {
		t.Fatalf("asked %q, %v", asked, err)
	}
	if h.password(t, "site") != "next-made-up" {
		t.Fatal("put back without a yes")
	}
	if err := client.UseAgain(t.Context(), "site", savedAt, values[2].Previous, yes); err != nil {
		t.Fatal(err)
	}
	if h.password(t, "site") != testPassword {
		t.Fatal("not put back")
	}
}

// A save over an account whose secret cannot be read would lose what it keeps,
// so it is refused, by a message that names the account and the way out.
func TestSaveOverAnUnreadableSecretNamesTheWayOut(t *testing.T) {
	h := importHarness(t)
	h.add(t, "site", "https://example.com", "")
	meta, _, err := h.store.Get(t.Context(), "site")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.store.Put(t.Context(), "site", meta, []byte(`{"unknown":1}`)); err != nil {
		t.Fatal(err)
	}
	h.prompt.answers = []string{"y", "ann", testPassword, ""}
	_, added := h.run(t, ExitError, "account", "add", "site", "--site", "https://example.com")
	s := serveMCP(t, h.deps, "--allow-save", "*", "--allow-overwrite")
	saved := s.call(t, true, "save_account", map[string]any{
		"alias": "site", "origins": []string{"https://example.com"}, "password": "made-up-next", // gitleaks:allow (made up)
	})
	_, imported := h.run(t, ExitError, "import",
		exportFile(t, "name,url,username,password\nsite,https://example.com,ann,made-up-next\n"))
	for path, said := range map[string]string{"account add": added, "save_account": saved, "import": imported} {
		for _, names := range []string{"site", "acred account rm"} {
			if !strings.Contains(said, names) {
				t.Errorf("%s does not say %q: %s", path, names, said)
			}
		}
	}
	h.run(t, ExitOK, "account", "rm", "--yes", "site")
}

// A previous password is not used over a command, which only a person at the
// terminal can give again.
func TestPreviousPasswordIsNotUsedOverACommand(t *testing.T) {
	h := newHarness(t)
	h.add(t, "site", "https://example.com", "")
	accounts := &vault.Service{Store: h.store}
	if err := accounts.Save(t.Context(), vault.Account{
		Alias: "site", Origins: []string{"https://example.com"}, PasswordCommand: "echo made-up",
		CreatedVia: vault.CreatedViaCLI,
	}, false); err != nil {
		t.Fatal(err)
	}
	summary, err := accounts.Lookup(t.Context(), "site")
	if err != nil {
		t.Fatal(err)
	}
	account, err := accounts.Reveal(t.Context(), summary)
	if err != nil || len(account.Previous) != 1 {
		t.Fatalf("previous = %d, %v", len(account.Previous), err)
	}
	err = tuiClient{deps: h.deps, reveals: revealAllow}.UseAgain(t.Context(), "site", summary.SavedAt,
		account.Previous[0].Replaced, func(context.Context, string) (bool, error) { return true, nil })
	if err == nil || !strings.Contains(err.Error(), "acred account add site") {
		t.Fatalf("err = %v", err)
	}
	if now, err := accounts.Lookup(t.Context(), "site"); err != nil || !now.SavedAt.Equal(summary.SavedAt) {
		t.Fatalf("the account changed: %v", err)
	}
}
