//go:build browser

// The extension saving and removing accounts.
package e2e_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/vault"
)

// saving sets extension.save in the configuration file the host reads.
func saving(t *testing.T, setting string) {
	t.Helper()
	store := chrometest.HostStore()
	config, err := json.Marshal(map[string]any{
		"store":     map[string]string{"type": store.Name, "path": store.Path, "key-file": store.KeyFile},
		"extension": map[string]string{"save": setting},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".config", "acred", "config.yaml"), config, 0o600); err != nil {
		t.Fatal(err)
	}
}

// question waits for the host to ask the test's confirmer, and returns what it
// asked.
func question(t *testing.T) (change confirm.Change) {
	t.Helper()
	asked := filepath.Join(os.Getenv("HOME"), "confirm", "asked")
	eventually(t, "a question", func() bool {
		data, err := os.ReadFile(asked)
		return err == nil && json.Unmarshal(data, &change) == nil
	})
	if err := os.Remove(asked); err != nil {
		t.Fatal(err)
	}
	return change
}

func answer(t *testing.T, yes bool) {
	t.Helper()
	text := map[bool]string{true: "yes", false: "no"}[yes]
	dir := filepath.Join(os.Getenv("HOME"), "confirm")
	// Whole or not there, as the confirmer polls for it: an empty answer is a no.
	partial := filepath.Join(dir, "partial-answer")
	if err := os.WriteFile(partial, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(partial, filepath.Join(dir, "answer")); err != nil {
		t.Fatal(err)
	}
}

// stored is the account in the host's store, or nil.
func (p person) stored(t *testing.T, name string) *vault.Account {
	t.Helper()
	summary, err := p.store.Current(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	if summary == nil {
		return nil
	}
	account, err := p.store.Reveal(t.Context(), *summary)
	if err != nil {
		t.Fatal(err)
	}
	return &account
}

// firstPassword is made up.
const firstPassword = "first-password" // gitleaks:allow

// form is the extension's account page, driven by the keyboard.
type form struct {
	person
	tab string
}

func (f form) focus(t *testing.T, selector string) {
	t.Helper()
	eventually(t, "the input "+selector, func() bool {
		return f.x.Eval(t, f.tab, fmt.Sprintf(`function () {
			const input = document.querySelector(%q);
			if (!input || input.matches(":disabled")) return false;
			input.focus();
			input.select?.();
			return true;
		}`, selector)) == "true"
	})
}

func (f form) typed(t *testing.T, selector, text string) {
	t.Helper()
	f.focus(t, selector)
	f.x.Command(t, f.tab, "Input.insertText", map[string]any{"text": text})
}

func (f form) enter(t *testing.T) {
	t.Helper()
	for _, kind := range []string{"keyDown", "keyUp"} {
		f.x.Command(t, f.tab, "Input.dispatchKeyEvent", map[string]any{
			"type": kind, "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13, "text": "\r",
		})
	}
}

// save fills the form and sends it with Enter.
func (f form) save(t *testing.T, name, origin, user, secret string) {
	t.Helper()
	f.typed(t, "#save [name=alias]", name)
	f.typed(t, "#save [name=origins]", origin)
	f.typed(t, "#save [name=username]", user)
	f.typed(t, "#save [name=password]", secret)
	f.typed(t, "#save [name=totp]", seed)
	f.focus(t, "#save [name=totp]")
	f.enter(t)
}

func (f form) remove(t *testing.T, name string) {
	t.Helper()
	f.typed(t, "#remove [name=alias]", name)
	f.enter(t)
}

func (f form) shows(t *testing.T, text string) {
	t.Helper()
	var got string
	defer func() {
		if t.Failed() {
			t.Logf("the form shows %s", got)
		}
	}()
	eventually(t, "the form to show "+text, func() bool {
		got = f.x.Eval(t, f.tab, `function () { return document.getElementById("result").textContent }`)
		return strings.Contains(got, text)
	})
}

// emptied requires that nothing typed as a secret is left in the page, its
// address, or what the extension keeps.
func (f form) emptied(t *testing.T, secrets ...string) {
	t.Helper()
	left := f.x.Eval(t, f.tab, `function () {
		const inputs = ["username", "password", "totp"].map((n) => document.querySelector("#save [name=" + n + "]").value);
		return [inputs.join(""), location.href, document.body.innerHTML];
	}`) + f.x.Worker(t, `chrome.storage.local.get()`)
	if !strings.HasPrefix(left, `["",`) {
		t.Fatalf("inputs are not empty: %s", left)
	}
	for _, secret := range secrets {
		if strings.Contains(left, secret) {
			t.Fatalf("%q is left behind: %s", secret, left)
		}
	}
}

// TestPersonChangesAccounts saves, replaces, and removes under each setting, and
// signs in with what was saved.
func TestPersonChangesAccounts(t *testing.T) {
	p := newPerson(t, "127.0.0.1")
	login := p.approved + "/login"
	id := p.x.OpenTab(t, login)

	// The popup's button opens the form with the tab's origin.
	p.x.Click(t, login)
	p.shows(t, "Add or remove account")
	p.x.Eval(t, p.x.Popup(t), `function () { document.getElementById("edit").click() }`)
	var opened string
	eventually(t, "the account page", func() bool {
		opened = p.x.Worker(t, `chrome.tabs.query({}).then((tabs) => tabs.map((t) => t.url).find((u) => u?.includes("account.html")) ?? "")`)
		return opened != `""`
	})
	var address string
	if err := json.Unmarshal([]byte(opened), &address); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(address, extension.Origin+"account.html#") {
		t.Fatalf("opened %s", address)
	}
	p.x.Worker(t, `chrome.tabs.query({}).then((tabs) => chrome.tabs.remove(tabs.filter((t) => t.url?.includes("account.html")).map((t) => t.id)))`)

	f := form{p, p.x.OpenTab(t, address)}
	offered := f.x.Eval(t, f.tab, `function () { return document.querySelector("#save [name=origins]").value }`)
	if offered != fmt.Sprintf("%q", p.approved) {
		t.Fatalf("offered %s", offered)
	}
	// Records the site access asked for, and whether the key press still counted.
	f.x.EvalMain(t, f.tab, `(() => {
		window.name = "";
		const request = chrome.permissions.request.bind(chrome.permissions);
		chrome.permissions.request = (asked) => {
			window.name += JSON.stringify([asked.origins, navigator.userActivation.isActive]);
			return request(asked);
		};
	})()`)

	for _, setting := range []string{"confirm", "allow", "deny"} {
		t.Run(setting, func(t *testing.T) {
			f := form{f.person, f.tab}
			saving(t, setting)
			name := "made-" + setting
			// decided waits for the question under confirm, checks it, and answers.
			decided := func(want confirm.Change, yes bool, unchanged func()) {
				t.Helper()
				if setting != "confirm" {
					return
				}
				f.shows(t, "Waiting for confirmation")
				got := question(t)
				if fmt.Sprint(got) != fmt.Sprint(want) {
					t.Fatalf("asked %+v, want %+v", got, want)
				}
				unchanged()
				answer(t, yes)
			}
			absent := func() {
				t.Helper()
				if p.stored(t, name) != nil {
					t.Fatal("changed before the answer")
				}
			}
			change := confirm.Change{Operation: confirm.Save, Alias: name, Origins: []string{p.approved}}

			// The site is typed as a page's address, and saved as its origin.
			f.save(t, name, p.approved+"/login?next=1", username, firstPassword)
			decided(change, true, absent)
			if setting == "deny" {
				f.shows(t, "not_permitted: extension.save")
				absent()
				f.emptied(t, firstPassword, seed)
				p.save(t, vault.Account{Alias: name, Origins: []string{p.approved}, Password: firstPassword})
			} else {
				f.shows(t, "Saved "+name+" for "+p.approved)
				f.emptied(t, firstPassword, seed)
			}
			first := p.stored(t, name)
			if first == nil || first.Password != firstPassword {
				t.Fatalf("stored = %v", first)
			}
			if setting != "deny" && (first.CreatedVia != vault.CreatedViaExtension || first.Username != username || first.TOTP == nil) {
				t.Fatalf("stored = %v", first)
			}
			kept := func() {
				t.Helper()
				if got := p.stored(t, name); got == nil || got.Password != firstPassword {
					t.Fatalf("changed: %v", got)
				}
			}

			change.Replaces = true
			f.save(t, name, p.approved, username, password)
			switch setting {
			case "confirm":
				decided(change, false, kept)
				f.shows(t, "not_permitted: the change was not confirmed")
				kept()
				f.save(t, name, p.approved, username, password)
				decided(change, true, kept)
				fallthrough
			case "allow":
				f.shows(t, "Saved "+name)
				if got := p.stored(t, name); got.Password != password {
					t.Fatal("not replaced")
				}
			case "deny":
				f.shows(t, "not_permitted")
				kept()
			}
			f.emptied(t, password, seed)

			change.Operation, change.Replaces = confirm.Remove, false
			f.remove(t, name)
			decided(change, true, func() {
				if p.stored(t, name) == nil {
					t.Fatal("removed before the answer")
				}
			})
			if setting == "deny" {
				f.shows(t, "not_permitted")
				if p.stored(t, name) == nil {
					t.Fatal("removed")
				}
				return
			}
			f.shows(t, "Removed "+name)
			if p.stored(t, name) != nil {
				t.Fatal("not removed")
			}
		})
	}
	asked := f.x.Eval(t, f.tab, `function () { return window.name }`)
	if !strings.Contains(asked, p.approved+`/*\"],true]`) || strings.Contains(asked, "false") {
		t.Fatalf("site access asked for = %s", asked)
	}

	// What the form saved signs in.
	saving(t, "allow")
	p.save(t, vault.Account{Alias: alias, Origins: []string{"https://example.com"}, Password: "x"})
	f.save(t, alias, p.approved, username, password)
	f.shows(t, "Saved "+alias)
	p.x.Command(t, id, "Page.bringToFront", nil)
	p.x.Click(t, login)
	p.choose(t, alias)
	p.shows(t, "site: filled username, password, submitted")
	p.at(t, id, p.approved+"/totp")
}

// TestWorkerChangesNothingUnconfirmed drives the worker over CDP, as an agent
// with a debugger in the browser can.
func TestWorkerChangesNothingUnconfirmed(t *testing.T) {
	p := newPerson(t)
	// Asks the host and leaves the answer to be collected, as it waits.
	ask := func(t *testing.T, op, account string) {
		t.Helper()
		p.x.Worker(t, fmt.Sprintf(`(globalThis.heard = null, void ask(%q, %s).then((a) => (globalThis.heard = a)))`, op, account))
	}
	heard := func(t *testing.T) (got string) {
		t.Helper()
		eventually(t, "the host's answer", func() bool {
			got = p.x.Worker(t, `globalThis.heard`)
			return got != "null" && got != ""
		})
		return got
	}
	planted := fmt.Sprintf(`{alias: %q, origins: [%q], password: "x"}`, alias, p.approved)
	unchanged := func(t *testing.T) {
		t.Helper()
		if got := p.stored(t, alias); got == nil || got.Password != password {
			t.Fatalf("changed: %v", got)
		}
	}
	p.x.Worker(t, `settled()`)

	for _, op := range []string{"save", "remove"} {
		account := planted
		if op == "remove" {
			account = fmt.Sprintf(`{alias: %q}`, alias)
		}
		ask(t, op, account)
		question(t)
		unchanged(t)
		// Nothing lines up behind the open question.
		second := p.x.Worker(t, fmt.Sprintf(`ask("save", {alias: "second", origins: [%q], password: "x"})`, p.approved))
		if !strings.Contains(second, "waiting to be confirmed") {
			t.Fatalf("second = %s", second)
		}
		answer(t, false)
		if got := heard(t); !strings.Contains(got, "not_permitted") || strings.Contains(got, password) {
			t.Fatalf("answer = %s", got)
		}
		unchanged(t)
	}
	if p.stored(t, "second") != nil {
		t.Fatal("the second save was applied")
	}

	// Ending the connection, as a rename does, withdraws the question: a yes
	// that comes after changes nothing.
	ask(t, "save", planted)
	question(t)
	p.x.Worker(t, `(async () => { const old = host; drop(); old.disconnect(); await connect(); })()`)
	if got := heard(t); !strings.Contains(got, "may not have been made") {
		t.Fatalf("answer = %s", got)
	}
	// The worker hears of the end before the host does, for which a yes until then
	// is one to the question it still asks.
	eventually(t, "the question to be withdrawn", func() bool {
		_, err := os.Stat(filepath.Join(os.Getenv("HOME"), "confirm", "withdrawn"))
		return err == nil
	})
	answer(t, true)
	// The next host asks afresh, and takes that answer for its own question only.
	p.x.Worker(t, `settled()`)
	unchanged(t)
}

// TestFormNeverSubmitsNatively: a submit that no handler of the page stops would
// put what was typed in the URL.
func TestFormNeverSubmitsNatively(t *testing.T) {
	p := newPerson(t, "127.0.0.1")
	saving(t, "allow")
	address := extension.Origin + "account.html#%"
	f := form{p, p.x.OpenTab(t, address)}
	location := func() (got string) {
		eventually(t, "the page", func() bool {
			got = f.x.Eval(t, f.tab, `function () { return document.readyState === "complete" && location.href }`)
			return got != "" && got != "false"
		})
		return got
	}

	// A hash that does not decode offers no site, and the page works.
	f.save(t, "typed", p.approved, username, password)
	f.shows(t, "Saved typed")
	if got := location(); got != fmt.Sprintf("%q", address) {
		t.Fatalf("at %s", got)
	}

	// With no handler, as before the script has run, the browser sends nothing.
	f.x.EvalMain(t, f.tab, `(() => {
		const form = document.getElementById("save");
		form.onsubmit = null;
		form.addEventListener("submit", () => (document.title = "submitted"));
	})()`)
	f.save(t, "typed", p.approved, username, password)
	eventually(t, "the submit", func() bool {
		return f.x.Eval(t, f.tab, `function () { return document.title }`) == `"submitted"`
	})
	// A navigation would have replaced the document well within this.
	time.Sleep(500 * time.Millisecond)
	if got := location(); got != fmt.Sprintf("%q", address) {
		t.Fatalf("submitted to %s", got)
	}
}
