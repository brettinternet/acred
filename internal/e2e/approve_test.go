//go:build browser

// A person's fill under extension.fill confirm.
package e2e_test

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/vault"
)

// asksBeforeFilling sets extension.fill in the configuration file of the host.
func asksBeforeFilling(t *testing.T) {
	t.Helper()
	store := chrometest.HostStore()
	configure(t, map[string]any{
		"store":     map[string]string{"type": store.Name, "path": store.Path, "key-file": store.KeyFile},
		"extension": map[string]string{"fill": "confirm"},
	})
}

// notAsked requires that no question waits.
func notAsked(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), "confirm", "asked")); !os.IsNotExist(err) {
		t.Fatalf("a question was asked: %v", err)
	}
}

func TestPersonApprovesEachSignIn(t *testing.T) {
	p := newPerson(t, "127.0.0.1")
	marker := filepath.Join(t.TempDir(), "ran")
	const watched = "watched"
	p.save(t, vault.Account{
		Alias: watched, Origins: []string{p.approved}, Username: username, TOTP: &p.totp,
		PasswordCommand: "touch " + vault.ShellQuote(marker) + " && printf %s " + vault.ShellQuote(password),
	})
	ask := func(name, page string) {
		t.Helper()
		want := confirm.Change{Operation: confirm.Fill, Alias: name, Origins: []string{page}}
		if got := question(t); !reflect.DeepEqual(got, want) {
			t.Fatalf("asked %+v, want %+v", got, want)
		}
	}
	empty := func(id string) {
		t.Helper()
		if got := p.x.Eval(t, id, chrometest.Values); strings.Trim(got, `[]",`) != "" {
			t.Fatalf("values = %s", got)
		}
	}
	open := func(id, path string) {
		t.Helper()
		p.x.ClosePopup(t)
		p.goTo(t, id, p.unapproved+"/") // a new document, so nothing is left over
		p.goTo(t, id, p.approved+path)
		p.x.Click(t, p.approved+path)
		p.x.Popup(t) // it opens later, and must not come after a ClosePopup
	}

	// Without the setting nothing is asked.
	id := p.x.OpenTab(t, p.approved+"/login")
	p.x.Click(t, p.approved+"/login")
	p.choose(t, alias)
	p.badge(t, "✓")
	notAsked(t)

	// Declined: no secret is read, which with the wrong key would fail before
	// the question, no command runs, and no code is reserved.
	asksBeforeFilling(t)
	key := chrometest.HostStore().KeyFile
	right, err := os.ReadFile(key)
	if err != nil {
		t.Fatal(err)
	}
	wrong := make([]byte, 32)
	wrong[0] = 1
	if err := os.WriteFile(key, []byte(base64.StdEncoding.EncodeToString(wrong)), 0o600); err != nil {
		t.Fatal(err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	codes := func() []string {
		t.Helper()
		found, err := filepath.Glob(filepath.Join(cache, "acred", "totp", "*", "*"))
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	before, posts := len(codes()), len(p.app.Posts())
	open(id, "/combined")
	p.choose(t, watched)
	ask(watched, p.approved)
	empty(id)
	answer(t, false)
	p.says(t, "The fill was not approved, so nothing was filled; extension.fill is confirm.")
	empty(id)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("the command ran: %v", err)
	}
	if got := len(codes()); got != before || len(p.app.Posts()) != posts {
		t.Fatalf("codes = %v, posts = %v", codes(), p.app.Posts())
	}
	if err := os.WriteFile(key, right, 0o600); err != nil {
		t.Fatal(err)
	}

	// An agent's fill over the socket is not asked about.
	p.x.ClosePopup(t)
	p.goTo(t, id, p.approved+"/login")
	p.cli(t, "", "fill", alias, "--extension", chrometest.Instance, "--only", "username")
	notAsked(t)
	if err := p.store.Delete(t.Context(), watched); err != nil {
		t.Fatal(err)
	}

	// A page without a form and one whose button stays disabled each ask once:
	// a second question would leave the fill running.
	for _, tc := range []struct{ path, prepare string }{
		{"/formless", ""},
		{"/login", `document.querySelector("button").disabled = true`},
	} {
		open(id, tc.path)
		if tc.prepare != "" {
			p.x.Eval(t, id, `function () { `+tc.prepare+` }`)
		}
		posts = len(p.app.Posts())
		p.x.ClosePopup(t)
		p.shortcut(t)
		ask(alias, p.approved)
		empty(id)
		answer(t, true)
		want, err := json.Marshal([]string{username, password})
		if err != nil {
			t.Fatal(err)
		}
		eventually(t, tc.path+" filled", func() bool {
			return p.x.Eval(t, id, chrometest.Values) == string(want) && p.quiet(t)
		})
		notAsked(t)
		if len(p.app.Posts()) != posts {
			t.Fatalf("%s: posts = %v", tc.path, p.app.Posts())
		}
	}

	// The menu asks too, and an approved fill signs in.
	open(id, "/login")
	p.x.ClosePopup(t)
	p.menu(t)
	ask(alias, p.approved)
	answer(t, true)
	p.badge(t, "✓")
	p.at(t, id, p.approved+"/home")
	// The one approval covered the code page too.
	notAsked(t)

	// A page that moves to another site while the person is asked gets nothing.
	open(id, "/login")
	posts = len(p.app.Posts())
	p.x.ClosePopup(t)
	p.menu(t)
	ask(alias, p.approved)
	p.goTo(t, id, p.unapproved+"/login")
	answer(t, true)
	p.badge(t, "!")
	empty(id)
	if len(p.app.Posts()) != posts {
		t.Fatalf("posts = %v", p.app.Posts())
	}
}

// Where acred cannot ask, as over SSH and on Linux, confirm refuses.
func TestFillRefusesWhereAcredCannotAsk(t *testing.T) {
	// The browser's host inherits it.
	t.Setenv("SSH_TTY", "/dev/ttys000")
	p := newPerson(t)
	asksBeforeFilling(t)
	login := p.approved + "/login"
	id := p.x.OpenTab(t, login)
	p.x.Click(t, login)
	p.choose(t, alias)
	p.says(t, "acred has no way to ask you here, so nothing was filled; extension.fill is confirm.")
	notAsked(t)
	if got := p.x.Eval(t, id, chrometest.Values); got != `["",""]` || len(p.app.Posts()) != 0 {
		t.Fatalf("values = %s, posts = %v", got, p.app.Posts())
	}
}
