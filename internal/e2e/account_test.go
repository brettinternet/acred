//go:build browser

// The extension saving and removing accounts.
package e2e_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/e2e"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/vault"
)

// saving sets extension.save in the configuration file the host reads.
func saving(t *testing.T, setting string) {
	t.Helper()
	store := chrometest.HostStore()
	configure(t, map[string]any{
		"store":     map[string]string{"type": store.Name, "path": store.Path, "key-file": store.KeyFile},
		"extension": map[string]string{"save": setting},
	})
}

// configure writes the configuration file the host reads.
func configure(t *testing.T, settings map[string]any) {
	t.Helper()
	config, err := json.Marshal(settings)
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

// stored is the account in the host's store, or nil. The extension may remove or
// replace it between the two reads.
func (p person) stored(t *testing.T, name string) *vault.Account {
	t.Helper()
	summary, err := p.store.Current(t.Context(), name)
	for {
		if err != nil {
			t.Fatal(err)
		}
		if summary == nil {
			return nil
		}
		read := *summary
		account, failed := p.store.Reveal(t.Context(), read)
		if failed == nil {
			return &account
		}
		// A fault of the store leaves what Current reads as it was.
		summary, err = p.store.Current(t.Context(), name)
		if err == nil && summary != nil && summary.SavedAt.Equal(read.SavedAt) && slices.Equal(summary.Origins, read.Origins) {
			t.Fatal(failed)
		}
	}
}

// newEditor is newPerson whose account has a username of its own, so that one
// saved in the form with the test application's is no second copy of it.
func newEditor(t *testing.T) person {
	t.Helper()
	p := newPerson(t)
	p.save(t, vault.Account{Alias: alias, Origins: []string{p.approved}, Username: "seeded", Password: password})
	return p
}

// firstPassword is made up.
const firstPassword = "first-password" // gitleaks:allow

// form is the extension's account form, in the popup, a window, or a tab, driven
// by the keyboard.
type form struct {
	person
	page string
}

// change opens the form from the popup's list, on an account, by way of its
// view, or, with no name, on a new one.
func (p person) change(t *testing.T, name string) form {
	t.Helper()
	f := form{p, p.x.Popup(t)}
	button := "main:not([hidden]) #first, #add:not([hidden])"
	if name != "" {
		button = fmt.Sprintf("[aria-label=%q]", "Open "+name)
	}
	eventually(t, "the form", func() bool {
		return p.x.Eval(t, f.page, fmt.Sprintf(`function () {
			if (document.getElementById("form").hidden) {
				const edit = document.getElementById("edit");
				if (edit.checkVisibility()) edit.click();
				else document.querySelector(%q)?.click();
			}
			return !document.getElementById("form").hidden && document.hasFocus() && document.activeElement.name;
		}`, button)) == `"username"`
	})
	return f
}

// offers returns the name and the sites the form was opened with.
func (f form) offers(t *testing.T) string {
	t.Helper()
	return f.x.Eval(t, f.page, `function () {
		const { alias, origins } = document.getElementById("save").elements;
		return alias.value + " " + origins.value;
	}`)
}

func (f form) focus(t *testing.T, selector string) {
	t.Helper()
	eventually(t, "the input "+selector, func() bool {
		return f.x.Eval(t, f.page, fmt.Sprintf(`function () {
			const input = document.querySelector(%q);
			if (!input || input.matches(":disabled")) return false;
			input.focus();
			input.select?.();
			return document.activeElement === input;
		}`, selector)) == "true"
	})
}

func (f form) typed(t *testing.T, name, text string) {
	t.Helper()
	f.focus(t, "[name="+name+"]")
	f.x.Command(t, f.page, "Input.insertText", map[string]any{"text": text})
}

// save fills the form in and sends it with Enter.
func (f form) save(t *testing.T, origin, user, secret string) {
	t.Helper()
	f.typed(t, "origins", origin)
	f.typed(t, "username", user)
	f.typed(t, "password", secret)
	f.typed(t, "totp", seed)
	f.press(t, f.page, "Enter")
}

// holds requires the inputs to hold what was typed, which is nowhere else: not
// in the page's address or what the extension keeps.
func (f form) holds(t *testing.T, user, secret, totp string) {
	t.Helper()
	got := f.x.Eval(t, f.page, `function () {
		const { username, password, totp } = document.getElementById("save").elements;
		return [username.value, password.value, totp.value];
	}`)
	if want := fmt.Sprintf("[%q,%q,%q]", user, secret, totp); got != want {
		t.Fatalf("inputs hold %s, want %s", got, want)
	}
	f.unkept(t, secret, totp)
}

// unkept requires that no secret is in the page's address or what the extension
// keeps.
func (f form) unkept(t *testing.T, secrets ...string) {
	t.Helper()
	left := f.x.Eval(t, f.page, `function () { return location.href }`) + f.keeps(t)
	for _, secret := range secrets {
		if secret != "" && strings.Contains(left, secret) {
			t.Fatalf("%q is kept: %s", secret, left)
		}
	}
}

// emptied requires that nothing typed as a secret is left in the page, its
// address, or what the extension keeps.
func (f form) emptied(t *testing.T, secrets ...string) {
	t.Helper()
	left := f.x.Eval(t, f.page, `function () {
		const { username, password, totp } = document.getElementById("save").elements;
		const fields = [...document.querySelectorAll("#fields .name, #fields .value")];
		const typed = [username, password, totp, ...fields].map((input) => input.value).join("");
		return [typed, location.href, document.body.innerHTML];
	}`) + f.keeps(t)
	if !strings.HasPrefix(left, `["",`) {
		t.Fatalf("inputs are not empty: %s", left)
	}
	for _, secret := range secrets {
		if strings.Contains(left, secret) {
			t.Fatalf("%q is left behind: %s", secret, left)
		}
	}
}

// keeps returns what the worker tells of a change and what the extension stores.
func (p person) keeps(t *testing.T) string {
	t.Helper()
	return p.x.InPage(t, `Promise.all([chrome.storage.local.get(), chrome.storage.session.get(), chrome.runtime.sendMessage({op: "state"})])`)
}

// TestPersonEditsAccount edits an account made at the terminal: a saved secret
// that is left alone stays, one typed over is replaced, and one that is cleared
// is removed unless it is restored.
func TestPersonEditsAccount(t *testing.T) {
	p := newEditor(t)
	saving(t, "confirm")
	p.save(t, vault.Account{
		Alias: "work", Origins: []string{p.approved}, UsernameCommand: "echo ann", Password: password,
		CreatedVia: vault.CreatedViaCLI, Values: map[string]string{"company": "initech"},
		SecretValues: map[string]string{"pin": firstPassword, "answer": firstPassword},
	})
	p.x.OpenTab(t, p.approved+"/login")
	p.x.Click(t, p.approved+"/login")
	p.shows(t, "work")
	popup := p.x.Popup(t)
	p.x.Eval(t, popup, `function () { document.querySelector('[aria-label="Open work"]').click() }`)
	// Of a secret only that it is there, and no command is run or shown.
	if shown := p.shows(t, "From a command", "company", "initech", "pin", "answer"); strings.Contains(shown, "echo ann") {
		t.Fatalf("shown: %s", shown)
	}
	// The username's input is disabled, so the name has the focus.
	f := form{p, popup}
	p.x.Eval(t, popup, `function () { document.getElementById("edit").click() }`)
	p.shows(t, "Edit work", "Add field")
	kept := func(when string) {
		t.Helper()
		left := f.x.Eval(t, f.page, `function () { return [document.body.innerHTML, ...[...document.querySelectorAll("input")].map((i) => i.value)] }`) + f.keeps(t)
		for _, secret := range []string{password, firstPassword, "echo ann"} {
			if strings.Contains(left, secret) {
				t.Fatalf("%s, %q is in the browser: %s", when, secret, left)
			}
		}
	}
	kept("in the form")

	// Typed over, by a first key that replaces the whole of it.
	f.focus(t, "[data-field=pin] .value")
	f.x.Command(t, f.page, "Input.insertText", map[string]any{"text": "2468"})
	// Emptied, restored, and left as saved.
	empty := func(selector string) {
		t.Helper()
		f.focus(t, selector)
		f.x.Command(t, f.page, "Input.insertText", map[string]any{"text": "x"})
		f.x.Eval(t, f.page, fmt.Sprintf(`function () {
			const input = document.querySelector(%q);
			input.value = "";
			input.dispatchEvent(new Event("input", { bubbles: true }));
		}`, selector))
		p.shows(t, "Restore")
	}
	empty("#password")
	f.x.Eval(t, f.page, `function () { document.querySelector("[data-field=password] .restore").click() }`)
	// Emptied, and left so.
	empty("[data-field=answer] .value")
	// Enter in a secret that is left alone saves, and keeps it.
	f.focus(t, "#password")
	f.press(t, f.page, "Enter")
	p.shows(t, "Waiting for approval…")
	want := confirm.Change{
		Operation: confirm.Edit, Alias: "work", Origins: []string{p.approved},
		Changed: []string{"pin"}, Removed: []string{"answer"}, Fixed: true,
	}
	if got := question(t); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("asked %+v, want %+v", got, want)
	}
	answer(t, true)
	p.views(t, "work")
	p.shows(t, "company")
	got := p.stored(t, "work")
	if got.Password != password || got.UsernameCommand != "echo ann" || got.Values["company"] != "initech" ||
		got.SecretValues["pin"] != "2468" || len(got.SecretValues) != 1 || got.CreatedVia != vault.CreatedViaCLI {
		t.Fatalf("stored = %v %v", got, got.SecretValues)
	}
	kept("after the save")

	// The name and what agents may do change with no secret typed, and the popup
	// returns to the account under its new name.
	eventually(t, "the account's view", func() bool {
		return p.x.Eval(t, popup, `function () {
			const edit = document.getElementById("edit");
			if (!edit.checkVisibility() || edit.disabled) return false;
			edit.click();
			const { elements } = document.getElementById("save");
			elements.alias.value = "job";
			elements.agents.value = "deny";
			document.getElementById("submit").click();
			return true;
		}`) == "true"
	})
	want = confirm.Change{
		Operation: confirm.Edit, Alias: "work", NewAlias: "job", Origins: []string{p.approved}, Agents: "deny", Fixed: true,
	}
	if got := question(t); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("asked %+v, want %+v", got, want)
	}
	answer(t, true)
	p.views(t, "job")
	p.shows(t, "company")
	got = p.stored(t, "job")
	if p.stored(t, "work") != nil || got == nil || got.Agents != "deny" || got.Password != password ||
		got.SecretValues["pin"] != "2468" {
		t.Fatalf("stored = %v", got)
	}
}

// TestPersonEditsSecretsByScript changes a saved secret without the events that
// typing fires: bullets are never saved as part of a value, and the saved secret
// is not kept under an input that shows another.
func TestPersonEditsSecretsByScript(t *testing.T) {
	p := newEditor(t)
	saving(t, "allow")
	p.x.OpenTab(t, p.approved+"/login")
	p.x.Click(t, p.approved+"/login")
	p.shows(t, alias)
	popup := p.x.Popup(t)
	p.x.Eval(t, popup, `function () { document.querySelector('[aria-label="Open `+alias+`"]').click() }`)
	f := p.change(t, alias)
	// An insertion amid the bullets, which fires input and no beforeinput.
	f.focus(t, "#password")
	f.x.Eval(t, f.page, `function () {
		document.getElementById("password").setSelectionRange(4, 4);
		document.execCommand("insertText", false, "exec");
	}`)
	p.shows(t, "stands for what is saved; type the whole new value.")
	if got := f.x.Eval(t, f.page, `function () { return document.getElementById("password").value }`); got != `""` {
		t.Fatalf("the input holds %s", got)
	}
	// Set with no event: bullets beside something else are not sent.
	send := func(value string) {
		t.Helper()
		f.x.Eval(t, f.page, fmt.Sprintf(`function () {
			const input = document.getElementById("password");
			input.value = %q;
			document.getElementById("submit").click();
		}`, value))
	}
	send("••••silent")
	if got := f.x.Eval(t, f.page, `function () { return document.getElementById("password").value }`); got != `""` {
		t.Fatalf("the input holds %s", got)
	}
	if got := p.stored(t, alias); got.Password != password {
		t.Fatalf("stored = %v", got)
	}
	// And anything else is what is saved, as the input shows it.
	f.x.Eval(t, f.page, `function () { document.querySelector("[data-field=password] .restore").click() }`)
	send("set-silently")
	eventually(t, "the password set with no event", func() bool {
		got := p.stored(t, alias)
		return got != nil && got.Password == "set-silently"
	})
}

// TestPersonChangesAccounts saves, replaces, and removes in the popup under each
// setting, and signs in with what was saved.
func TestPersonChangesAccounts(t *testing.T) {
	p := newEditor(t)
	login := p.approved + "/login"
	id := p.x.OpenTab(t, login)
	tabs := p.x.Worker(t, `chrome.tabs.query({}).then((tabs) => tabs.length)`)

	for _, setting := range []string{"confirm", "allow", "deny"} {
		t.Run(setting, func(t *testing.T) {
			p := p
			saving(t, setting)
			p.x.ClosePopup(t)
			p.x.Click(t, login)
			name := "made-" + setting
			// decided waits for the question under confirm, checks it, and answers.
			decided := func(f form, want confirm.Change, yes bool, unchanged func(), secrets ...string) {
				t.Helper()
				if setting != "confirm" {
					return
				}
				p.shows(t, "Waiting for approval…")
				got := question(t)
				if fmt.Sprint(got) != fmt.Sprint(want) {
					t.Fatalf("asked %+v, want %+v", got, want)
				}
				if got := f.x.Eval(t, f.page, `function () {
					return document.querySelector("#save input[name=password]").matches(":disabled");
				}`); got != "true" {
					t.Fatalf("inputs disabled = %s", got)
				}
				f.unkept(t, secrets...)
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

			// The tab's sign-in page is offered, and its host as a name. The site is typed
			// as a page's address, and saved as its origin, with the page to open.
			f := p.change(t, "")
			offered := login
			if setting == "deny" {
				offered = p.approved // nothing can be added, so no page is offered
			}
			if got := f.offers(t); got != fmt.Sprintf("%q", "127.0.0.1 "+offered) {
				t.Fatalf("offered %s", got)
			}
			f.typed(t, "alias", name)
			f.save(t, p.approved+"/login?next=1", username, firstPassword)
			decided(f, change, true, absent, firstPassword, seed)
			if setting == "deny" {
				p.says(t, "The configuration file sets extension.save to deny, so nothing is saved or removed.")
				absent()
				f.holds(t, username, firstPassword, seed)
				p.save(t, vault.Account{Alias: name, Origins: []string{p.approved}, Password: firstPassword})
				p.x.Eval(t, f.page, `function () { document.getElementById("back").click() }`)
			}
			// It is listed, in the same popup.
			p.shows(t, name, "Allow agents")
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

			// Under deny the account was put there with a password alone.
			edit := confirm.Change{
				Operation: confirm.Edit, Alias: name, Origins: []string{p.approved}, Changed: []string{"password"},
			}
			f = p.change(t, name)
			page := first.Page
			if setting == "deny" {
				page = p.approved // put there without one
			}
			if got := f.offers(t); got != fmt.Sprintf("%q", name+" "+page) || setting != "deny" && page != login {
				t.Fatalf("offered %s", got)
			}
			f.save(t, page, username, password)
			switch setting {
			case "confirm":
				decided(f, edit, false, kept, password, seed)
				p.says(t, "The change was not confirmed; nothing was changed.")
				kept()
				f.holds(t, username, password, seed)
				f.press(t, f.page, "Enter") // without typing again
				decided(f, edit, true, kept, password, seed)
				fallthrough
			case "allow":
				p.views(t, name)
				p.shows(t, "TOTP code")
				f.emptied(t, password, seed)
				if got := p.stored(t, name); got.Password != password {
					t.Fatal("not replaced")
				}
				f = p.change(t, name)
			case "deny":
				p.says(t, "The configuration file sets extension.save to deny, so nothing is saved or removed.")
				kept()
				f.holds(t, username, password, seed)
			}

			// The first press only asks.
			change.Operation = confirm.Remove
			f.focus(t, "#remove")
			f.press(t, f.page, "Enter")
			p.shows(t, "Remove "+name+"?")
			present := func() {
				t.Helper()
				if p.stored(t, name) == nil {
					t.Fatal("removed before the answer")
				}
			}
			present()
			f.press(t, f.page, "Enter")
			decided(f, change, true, present)
			if setting == "deny" {
				p.says(t, "The configuration file sets extension.save to deny, so nothing is saved or removed.")
				present()
				return
			}
			if shown := p.shows(t, alias, "Allow agents"); strings.Contains(shown, name) {
				t.Fatalf("still listed: %s", shown)
			}
			if p.stored(t, name) != nil {
				t.Fatal("not removed")
			}
		})
	}
	if got := p.x.Worker(t, `chrome.tabs.query({}).then((tabs) => tabs.length)`); got != tabs {
		t.Fatalf("%s tabs, want %s", got, tabs)
	}

	// What the form saved signs in.
	saving(t, "allow")
	p.x.ClosePopup(t)
	p.x.Click(t, login)
	f := p.change(t, "")
	f.typed(t, "alias", "made")
	f.save(t, p.approved, username, password)
	p.choose(t, "made")
	p.closes(t)
	p.at(t, id, p.approved+"/totp")
}

// TestPersonAddsFields saves an account with a further field of each kind in the
// popup, past a row that is refused and a declined approval, and signs in with
// it.
func TestPersonAddsFields(t *testing.T) {
	p := newEditor(t)
	saving(t, "confirm")
	login := p.approved + "/login/pin"
	id := p.x.OpenTab(t, login)
	p.x.Click(t, login)
	f := p.change(t, "")
	f.typed(t, "alias", "made")
	f.typed(t, "username", username)
	f.typed(t, "password", password)
	add := func() {
		t.Helper()
		f.focus(t, "#more")
		f.press(t, f.page, "Enter")
	}
	insert := func(text string) {
		t.Helper()
		f.x.Command(t, f.page, "Input.insertText", map[string]any{"text": text})
	}
	// masked returns the type of each row's value, and whether it has "Show".
	masked := func() string {
		t.Helper()
		return f.x.Eval(t, f.page, `function () {
			return [...document.querySelectorAll(".added")].map((row) =>
				row.querySelector(".value").type + (row.querySelector(".show").hidden ? "" : "+show")).join(" ");
		}`)
	}
	click := func(selector string) {
		t.Helper()
		f.x.Eval(t, f.page, fmt.Sprintf(`function () { document.querySelector(%q).click() }`, selector))
	}

	// A line break, which the input would take as a space, is refused, dropped
	// text too, and nothing of the text is taken.
	const broken = "A password has no control characters, such as a tab or a line break."
	f.focus(t, "[name=password]")
	var at []float64
	if err := json.Unmarshal([]byte(f.x.Eval(t, f.page, `function () {
		const { x, y, width, height } = document.getElementById("password").getBoundingClientRect();
		return [x + width / 2, y + height / 2];
	}`)), &at); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"dragEnter", "dragOver", "drop"} {
		f.x.Command(t, f.page, "Input.dispatchDragEvent", map[string]any{"type": kind, "x": at[0], "y": at[1],
			"data": map[string]any{"dragOperationsMask": 1,
				"items": []any{map[string]any{"mimeType": "text/plain", "data": "dropped\r\ntext"}}}})
	}
	p.says(t, broken)
	f.holds(t, username, password, "")

	// "Add field" puts the focus on the name.
	add()
	insert("account")
	add()
	insert("pin")
	add() // left empty, and ignored
	f.focus(t, ".added:nth-child(2) .value")
	insert(e2e.PIN + "\n") // a break at the very end is dropped
	f.focus(t, ".added:nth-child(2) .value")
	insert("in\nserted")
	p.says(t, "A field value is 1 to 512 bytes, or 4096 for a secret one, with no control characters.")
	if got := masked(); got != `"password password+show password"` {
		t.Fatalf("new rows are %s", got)
	}
	click(".added:nth-child(2) .show")
	if got := masked(); got != `"password text+show password"` {
		t.Fatalf("shown rows are %s", got)
	}

	// A name with no value is refused, and nothing is sent.
	f.press(t, f.page, "Enter")
	p.says(t, "A field needs a name and a value.")
	f.focus(t, ".added:nth-child(1) .value")
	insert(e2e.AccountID)
	click(".added:nth-child(1) .secret")
	if got := masked(); got != `"text text+show password"` {
		t.Fatalf("rows are %s", got)
	}

	fields := func() string {
		t.Helper()
		return f.x.Eval(t, f.page, `function () {
			return [...document.querySelectorAll("#fields .name, #fields .value")].map((input) => input.value);
		}`)
	}
	typed := fmt.Sprintf(`["account",%q,"pin",%q,"",""]`, e2e.AccountID, e2e.PIN)
	f.press(t, f.page, "Enter")
	question(t)
	if got := masked(); got != `"text password+show password"` {
		t.Fatalf("sent rows are %s", got)
	}
	f.unkept(t, password, e2e.PIN, e2e.AccountID)
	answer(t, false)
	p.says(t, "The change was not confirmed; nothing was changed.")
	if got := fields(); got != typed {
		t.Fatalf("after a declined approval the rows hold %s", got)
	}
	f.holds(t, username, password, "")

	f.press(t, f.page, "Enter")
	question(t)
	answer(t, true)
	p.shows(t, "made", "Allow agents")
	got := p.stored(t, "made")
	if got == nil || got.Values["account"] != e2e.AccountID || got.SecretValues["pin"] != e2e.PIN ||
		len(got.Values) != 1 || len(got.SecretValues) != 1 {
		t.Fatal("not stored as typed")
	}
	if got.Page != login {
		t.Errorf("saved on %s, the page to open is %q", login, got.Page)
	}
	f.emptied(t, password, e2e.PIN)

	p.choose(t, "made")
	p.closes(t)
	eventually(t, "the sign-in", func() bool {
		return p.x.Eval(t, id, `function () { return document.body.innerText }`) == `"Welcome to the account"`
	})
}

// TestUnexpectedFailure fails a fill, a save, and a removal inside the worker, by
// breaking once a browser function that each calls. The open popup says so, and
// the next of each works with the same worker. It also stops the worker while it
// has a fill and a save, before it answers: the popup stays open and says so.
func TestUnexpectedFailure(t *testing.T) {
	p := newPerson(t)
	saving(t, "allow")
	login := p.approved + "/login"
	id := p.x.OpenTab(t, login)
	breakOnce := func(api, method string) {
		t.Helper()
		p.x.Worker(t, fmt.Sprintf(`void ((real) => {
			%[1]s.%[2]s = () => {
				%[1]s.%[2]s = real;
				throw new Error("broken");
			};
		})(%[1]s.%[2]s)`, api, method))
	}

	p.x.Click(t, login)
	p.shows(t, alias)
	breakOnce("chrome.tabs", "query")
	p.choose(t, alias)
	p.says(t, "The extension failed; nothing was filled.")
	// Holds the worker in its next call of a browser function, which it makes
	// before it answers the popup, and stops it there.
	stopDuring := func(api, method string, ask func()) {
		t.Helper()
		popup := p.x.Popup(t)
		p.x.EvalMain(t, popup, `void (document.title = "",
			new BroadcastChannel("held").onmessage = () => (document.title = "held"))`)
		p.x.Worker(t, fmt.Sprintf(`void (%s.%s = () => {
			new BroadcastChannel("held").postMessage(null);
			for (;;);
		})`, api, method))
		ask()
		eventually(t, "the worker held in "+method, func() bool {
			return p.x.Eval(t, popup, `function () { return document.title }`) == `"held"`
		})
		p.x.StopWorker(t)
	}
	stopDuring("chrome.tabs", "query", func() { p.choose(t, alias) })
	p.says(t, "The extension stopped before it answered.")
	p.choose(t, alias)
	p.closes(t)
	p.at(t, id, p.approved+"/home")

	p.x.Click(t, p.approved+"/home")
	f := p.change(t, "")
	f.typed(t, "alias", "made")
	breakOnce("chrome.action", "setBadgeText")
	f.save(t, p.approved, "made-user", password)
	p.says(t, "The extension failed; the change may not have been made.")
	if p.stored(t, "made") != nil {
		t.Fatal("saved")
	}
	f.save(t, p.approved, "made-user", password)
	p.shows(t, "made", "Allow agents")

	f = p.change(t, "made")
	remove := func() {
		t.Helper()
		f.focus(t, "#remove")
		f.press(t, f.page, "Enter")
		p.shows(t, "Remove made?")
		f.press(t, f.page, "Enter")
	}
	breakOnce("chrome.action", "setBadgeText")
	remove()
	p.says(t, "The extension failed; the change may not have been made.")
	if p.stored(t, "made") == nil {
		t.Fatal("removed")
	}
	remove()
	eventually(t, "the removal", func() bool { return p.stored(t, "made") == nil })

	f = p.change(t, "")
	f.typed(t, "alias", "made")
	stopDuring("chrome.action", "setBadgeText", func() { f.save(t, p.approved, "made-user", password) })
	p.says(t, "The extension stopped before it answered; the change may not have been made.")
	f.save(t, p.approved, "made-user", password)
	p.shows(t, "made", "Allow agents")
}

// TestChangeOutlivesItsPopup: the system's dialog takes the focus, which closes
// the popup that asked.
func TestChangeOutlivesItsPopup(t *testing.T) {
	p := newEditor(t)
	login := p.approved + "/login"
	p.x.OpenTab(t, login)
	for _, yes := range []bool{false, true} {
		p.x.Click(t, login)
		f := p.change(t, "")
		f.typed(t, "alias", "made")
		f.save(t, p.approved, username, password)
		question(t)
		p.x.ClosePopup(t)
		// Opened again meanwhile, it says so, and changes nothing else.
		p.x.Click(t, login)
		p.shows(t, "Waiting for approval…", alias)
		p.x.ClosePopup(t)
		if kept := p.keeps(t); strings.Contains(kept, password) || strings.Contains(kept, seed) || strings.Contains(kept, username) {
			t.Fatalf("kept %s", kept)
		}
		answer(t, yes)
		if yes {
			p.badge(t, "✓")
			break
		}
		p.badge(t, "!")
		p.x.Click(t, login)
		p.says(t, "made: the change was not confirmed; nothing was changed.")
		p.badge(t, "")
		p.x.ClosePopup(t)
	}
	if got := p.stored(t, "made"); got == nil || got.Password != password {
		t.Fatalf("stored = %v", got)
	}
}

// TestFormInAWindow opens the form beside the browser, which takes only the name
// and the sites along.
func TestFormInAWindow(t *testing.T) {
	p := newEditor(t)
	saving(t, "allow")
	login := p.approved + "/login"
	p.x.OpenTab(t, login)
	p.x.Click(t, login)
	f := p.change(t, "")
	f.typed(t, "password", firstPassword)
	// Going back to the list leaves nothing in the form.
	p.x.Eval(t, f.page, `function () { document.getElementById("back").click() }`)
	f.emptied(t, firstPassword)
	f = p.change(t, "")
	f.typed(t, "alias", "made")
	f.typed(t, "username", username)
	f.typed(t, "password", firstPassword)
	f.typed(t, "totp", seed)
	p.x.Eval(t, f.page, `function () {
		document.getElementById("more").click();
		const row = document.querySelector(".added");
		row.querySelector(".name").value = "pin";
		row.querySelector(".value").value = "804627915";
		document.getElementById("window").click();
	}`)
	windows := func() string {
		return p.x.Worker(t, `chrome.windows.getAll({ windowTypes: ["popup"] }).then((all) => all.length)`)
	}
	eventually(t, "the window", func() bool { return windows() == "1" })
	eventually(t, "the popup to give way", func() bool { return p.x.Popup(t) != f.page })

	f.page = p.x.Popup(t)
	eventually(t, "the name and the page", func() bool {
		return f.offers(t) == fmt.Sprintf("%q", "made "+login)
	})
	f.emptied(t, username, firstPassword, seed, e2e.PIN)
	f.save(t, p.approved, username, password)
	eventually(t, "the window to close", func() bool { return windows() == "0" })
	if got := p.stored(t, "made"); got == nil || got.Password != password {
		t.Fatalf("stored = %v", got)
	}
}

// TestWorkerChangesNothingUnconfirmed drives the extension over CDP, as an agent
// with a debugger in the browser can: its pages, and a host of the worker's own.
func TestWorkerChangesNothingUnconfirmed(t *testing.T) {
	p := newEditor(t)
	page := p.x.OpenTab(t, extension.Origin+"options.html")
	// Asks the worker and leaves the answer to be collected, as it waits.
	ask := func(t *testing.T, op, account string) {
		t.Helper()
		p.x.EvalMain(t, page, fmt.Sprintf(`(globalThis.heard = null, void chrome.runtime.sendMessage({op: %q, account: %s}).then((a) => (globalThis.heard = a)))`, op, account))
	}
	heard := func(t *testing.T) (got string) {
		t.Helper()
		eventually(t, "the host's answer", func() bool {
			got = p.x.EvalMain(t, page, `globalThis.heard`)
			return got != "null" && got != ""
		})
		return got
	}
	// direct asks a host that the worker starts for itself, past all the
	// extension does, to save.
	direct := func(t *testing.T, account string) string {
		t.Helper()
		return p.x.Worker(t, fmt.Sprintf(`new Promise((resolve) => {
			const port = chrome.runtime.connectNative(%q);
			port.onMessage.addListener(({ id, op, result, error }) => {
				if (op || id !== 2) return;
				port.disconnect();
				resolve({ result, error });
			});
			port.postMessage({ id: 1, op: "hello", args: { protocol: 14, script: "", name: "direct", product: "" } });
			port.postMessage({ id: 2, op: "save", args: %s });
		})`, extension.HostName, account))
	}
	planted := fmt.Sprintf(`{alias: %q, origins: [%q], password: "x", replaces: {alias: %q, saved_at: %q}}`,
		alias, p.approved, alias, p.stored(t, alias).SavedAt.Format(time.RFC3339Nano))
	unchanged := func(t *testing.T) {
		t.Helper()
		if got := p.stored(t, alias); got == nil || got.Password != password {
			t.Fatalf("changed: %v", got)
		}
	}

	for _, op := range []string{"save", "remove"} {
		account := planted
		if op == "remove" {
			account = fmt.Sprintf(`{alias: %q}`, alias)
		}
		ask(t, op, account)
		question(t)
		unchanged(t)
		// Nothing lines up behind the open question.
		another := fmt.Sprintf(`{alias: "second", origins: [%q], password: "x"}`, p.approved)
		second := p.x.InPage(t, fmt.Sprintf(`chrome.runtime.sendMessage({op: "save", account: %s})`, another))
		for _, refused := range []string{second, direct(t, another)} {
			if !strings.Contains(refused, "waiting to be confirmed") {
				t.Fatalf("second = %s", refused)
			}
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
	p.x.InPage(t, `chrome.runtime.sendMessage({op: "rename", name: "chromium"})`)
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
	p.x.InPage(t, `chrome.runtime.sendMessage({op: "state"})`)
	unchanged(t)
}

// TestFormNeverSubmitsNatively: a submit that no handler of the page stops would
// put what was typed in the URL.
func TestFormNeverSubmitsNatively(t *testing.T) {
	p := newEditor(t)
	saving(t, "deny") // which leaves the form open
	address := extension.Origin + "popup.html#%"
	f := form{p, p.x.OpenTab(t, address)}
	location := func() (got string) {
		eventually(t, "the page", func() bool {
			got = f.x.Eval(t, f.page, `function () { return document.readyState === "complete" && location.href }`)
			return got != "" && got != "false"
		})
		return got
	}

	// A hash that does not decode offers no site, and the page works.
	f.typed(t, "alias", "typed")
	f.save(t, p.approved, username, password)
	p.says(t, "The configuration file sets extension.save to deny, so nothing is saved or removed.")
	if got := location(); got != fmt.Sprintf("%q", address) {
		t.Fatalf("at %s", got)
	}

	// With no handler, as before the script has run, the browser sends nothing.
	f.x.EvalMain(t, f.page, `(() => {
		const form = document.getElementById("save");
		form.onsubmit = null;
		form.addEventListener("submit", () => (document.title = "submitted"));
	})()`)
	f.save(t, p.approved, username, password)
	eventually(t, "the submit", func() bool {
		return f.x.Eval(t, f.page, `function () { return document.title }`) == `"submitted"`
	})
	// A navigation would have replaced the document well within this.
	time.Sleep(500 * time.Millisecond)
	if got := location(); got != fmt.Sprintf("%q", address) {
		t.Fatalf("submitted to %s", got)
	}
}
