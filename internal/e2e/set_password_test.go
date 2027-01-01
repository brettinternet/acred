//go:build browser

// A password that acred makes for a form that sets or changes one.
package e2e_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/vault"
)

// recordTold has the worker keep, in told, every message between it and the
// extension's pages, and every one of the host but the calls that fill.
func recordTold(t *testing.T) func(dir string) {
	return func(dir string) {
		path := filepath.Join(dir, "worker.js")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		source := string(data)
		for old, altered := range map[string]string{
			"void receive(port, message)": `{ if (message.op !== "call") told.push(JSON.stringify(message)); ` +
				`void receive(port, message); }`,
			".then(respond);": `.then((answered) => { told.push(JSON.stringify([request, answered])); respond(answered); });`,
		} {
			if strings.Count(source, old) != 1 {
				t.Fatalf("worker.js has not one %q", old)
			}
			source = strings.Replace(source, old, altered, 1)
		}
		if err := os.WriteFile(path, []byte("var told = [];\n"+source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func newRecorded(t *testing.T, granted ...string) person {
	t.Helper()
	p := newPersonWith(t, func() chrometest.Extension {
		return chrometest.StartAlteredExtension(t, recordTold(t), granted...)
	})
	p.save(t, vault.Account{Alias: alias, Origins: []string{p.approved}, Username: username, Password: password})
	return p
}

// untold requires that no message but a fill's call held any of the passwords.
func (p person) untold(t *testing.T, passwords ...string) {
	t.Helper()
	told := p.x.Worker(t, `told.join("\n")`)
	if !strings.Contains(told, "alias") {
		t.Fatalf("nothing was recorded: %s", told)
	}
	for _, secret := range passwords {
		quoted, err := json.Marshal(secret)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(told+p.keeps(t), strings.Trim(string(quoted), `"`)) {
			t.Fatal("a message holds a generated password")
		}
	}
}

// visit has the tab show a new document of the path, with acred's popup on it.
func (p person) visit(t *testing.T, tab, path, prepare string) {
	t.Helper()
	p.x.ClosePopup(t)
	p.goTo(t, tab, p.unapproved+"/")
	p.goTo(t, tab, p.approved+path)
	if prepare != "" {
		p.x.Eval(t, tab, `function () { `+prepare+` }`)
	}
	p.x.Click(t, p.approved+path)
	p.x.Popup(t) // it opens later, and must not come after a ClosePopup
}

// generate saves a new account of the name with a generated password.
func (p person) generate(t *testing.T, name string) {
	t.Helper()
	f := p.change(t, "")
	f.focus(t, "[name=alias]")
	p.x.Command(t, f.page, "Input.insertText", map[string]any{"text": name})
	f.typed(t, "username", name+"@example.com")
	if got := p.x.Eval(t, f.page, `function () {
		document.getElementById("generate").click();
		return document.activeElement.placeholder;
	}`); got != `"Generated when saved"` {
		t.Fatalf("the password input says %s", got)
	}
	p.x.Eval(t, f.page, `function () { document.getElementById("submit").click() }`)
}

// changePassword opens the account and presses "Change password".
func (p person) changePassword(t *testing.T, name string) {
	t.Helper()
	popup := p.x.Popup(t)
	eventually(t, "Change password", func() bool {
		return p.x.Eval(t, popup, fmt.Sprintf(`function () {
			const change = document.getElementById("change");
			if (change.checkVisibility() && !change.disabled) {
				change.click();
				return true;
			}
			if (document.getElementById("account").hidden) document.querySelector(%q)?.click();
			return false;
		}`, fmt.Sprintf("[aria-label=%q]", "Open "+name))) == "true"
	})
}

// press clicks the popup's button of that text.
func (p person) pressButton(t *testing.T, text string) {
	t.Helper()
	popup := p.x.Popup(t)
	eventually(t, "the button "+text, func() bool {
		return p.x.Eval(t, popup, fmt.Sprintf(`function () {
			const button = [...document.querySelectorAll("button")].find(
				(b) => b.textContent === %q && b.checkVisibility() && !b.disabled);
			button?.click();
			return !!button;
		}`, text)) == "true"
	})
}

// generated returns the account's password, which has to be one acred made of
// that length.
func (p person) generated(t *testing.T, name string, length int) string {
	t.Helper()
	account := p.stored(t, name)
	if account == nil {
		t.Fatalf("%q was not saved", name)
	}
	got := account.Password
	if len(got) != length || got == password {
		t.Fatalf("a password of %d characters was stored, want %d made ones", len(got), length)
	}
	for _, class := range []string{
		"abcdefghijklmnopqrstuvwxyz", "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "0123456789", "-_.!@#%*",
	} {
		if !strings.ContainsAny(got, class) {
			t.Fatalf("the password has none of %q", class)
		}
	}
	return got
}

// takesAway has the page remove its form as the first input of it is written.
const takesAway = `window.form = document.forms[0];
	form.addEventListener("input", () => form.remove(), { once: true })`

// formGone removes the tab's form, until formBack.
func (p person) formGone(t *testing.T, tab string) {
	t.Helper()
	p.x.Eval(t, tab, `function () { window.form = document.forms[0]; form.remove() }`)
}

func (p person) formBack(t *testing.T, tab string) {
	t.Helper()
	p.x.Eval(t, tab, `function () { document.body.append(form) }`)
}

// window has the popup make way for a window, by the button of that ID.
func (p person) window(t *testing.T, button string) {
	t.Helper()
	popup := p.x.Popup(t)
	p.x.Eval(t, popup, fmt.Sprintf(`function () { document.getElementById(%q).click() }`, button))
	eventually(t, "the window", func() bool { return p.x.PopupOpen(t) && p.x.Popup(t) != popup })
}

// approve answers yes to the one question, which is returned.
func approve(t *testing.T) confirm.Change {
	t.Helper()
	asked := question(t)
	answer(t, true)
	return asked
}

// unmarkAll takes every mark and word that says which password is which.
const unmarkAll = `document.querySelectorAll("[type=password]").forEach((el, i) => {
	el.removeAttribute("autocomplete");
	el.name = el.id = "field" + i;
	el.labels[0].firstChild.textContent = "Password ";
})`

// configureHost sets what a save and a fill take in the host's configuration.
func configureHost(t *testing.T, save, fill string) {
	t.Helper()
	store := chrometest.HostStore()
	configure(t, map[string]any{
		"store":     map[string]string{"type": store.Name, "path": store.Path, "key-file": store.KeyFile},
		"extension": map[string]string{"save": save, "fill": fill},
	})
}

// TestPersonSignsUp saves a new account with a generated password, which is
// filled into the sign-up form.
func TestPersonSignsUp(t *testing.T) {
	p := newRecorded(t)
	id := p.x.OpenTab(t, p.approved+"/register")

	// Declined: nothing is saved, and the page is as it was.
	p.visit(t, id, "/register", "")
	p.generate(t, "declined")
	question(t)
	answer(t, false)
	p.shows(t, "The change was not confirmed")
	if p.stored(t, "declined") != nil || strings.Trim(p.x.Eval(t, id, chrometest.Values), `[]",`) != "" {
		t.Fatal("a declined save saved or filled")
	}

	// A form that takes 16 characters gets that many, and the store the same.
	p.visit(t, id, "/register", `for (const el of document.querySelectorAll("[type=password]")) el.maxLength = 16`)
	p.generate(t, "short")
	approve(t)
	var short string
	eventually(t, "the account", func() bool { return p.stored(t, "short") != nil })
	short = p.generated(t, "short", 16)
	p.left(t, id, "confirm", "short@example.com", short, short)
	p.closes(t)

	// Under 12 is refused before anything is asked or saved.
	p.visit(t, id, "/register", `document.querySelector("[type=password]").maxLength = 11`)
	p.generate(t, "tooshort")
	p.shows(t, "The site takes at most 11 characters, and acred makes no password shorter than 12.")
	notAsked(t)
	if p.stored(t, "tooshort") != nil {
		t.Fatal("saved a password the site cannot take")
	}

	// Nor is one that the site takes for too short.
	p.visit(t, id, "/register", `document.querySelector("[type=password]").minLength = 25`)
	p.generate(t, "toolong")
	p.shows(t, "The site takes no password shorter than 25 characters, and acred makes one of 24.")
	notAsked(t)
	if p.stored(t, "toolong") != nil {
		t.Fatal("saved a password the site cannot take")
	}

	// The form leaves while the person is asked: nothing is saved.
	p.visit(t, id, "/register", "")
	p.generate(t, "gone")
	question(t)
	p.formGone(t, id)
	answer(t, true)
	p.shows(t, "The page changed before the save, so nothing was saved; try again.")
	notAsked(t)
	if p.stored(t, "gone") != nil {
		t.Fatal("saved for a page that cannot be filled")
	}

	// A limit that shrinks while the person is asked saves nothing.
	p.visit(t, id, "/register", "")
	p.generate(t, "shrunk")
	question(t)
	p.x.Eval(t, id, `function () { document.querySelector("[type=password]").maxLength = 16 }`)
	answer(t, true)
	p.shows(t, "The page changed before the save, so nothing was saved; try again.")
	if p.stored(t, "shrunk") != nil {
		t.Fatal("saved a password the site no longer takes")
	}

	// With nothing to fill, the account is saved, and that is said.
	p.visit(t, id, "/register", `document.forms[0].remove()`)
	p.generate(t, "nowhere")
	approve(t)
	p.shows(t, "Saved; nothing was filled")

	// So it is where the popup closed behind the question.
	p.visit(t, id, "/register", `document.forms[0].remove()`)
	p.generate(t, "behind")
	question(t)
	p.x.ClosePopup(t)
	answer(t, true)
	eventually(t, "the note, and no mark", func() bool {
		return p.x.InPage(t, `Promise.all([chrome.action.getBadgeText({}), chrome.runtime.sendMessage({op: "state"})])
			.then(([text, { failure }]) => [text, failure?.message ?? null])`) == `["","Saved; nothing was filled"]`
	})
	p.x.Click(t, p.approved+"/register")
	p.shows(t, "Saved; nothing was filled")

	// It leaves during the fill: saved, said, and filled again.
	p.visit(t, id, "/register", takesAway)
	p.generate(t, "unfilled")
	approve(t)
	p.shows(t, "The new password is saved, but the password fields changed", "Fill again")
	made := p.generated(t, "unfilled", vault.GeneratedLength)
	p.formBack(t, id)
	p.pressButton(t, "Fill again")
	approve(t)
	p.left(t, id, "confirm", "unfilled@example.com", made, made)
	p.untold(t, short, made)

	// From the popup, its window, and a form alone, the account keeps the page
	// to open, and its tab, which is another thing, is filled.
	for _, view := range []string{"popup", "list-window", "window"} {
		p.visit(t, id, "/register", "")
		p.x.ClosePopup(t)
		p.x.Eval(t, id, `function () { history.replaceState(null, "", "/signin") }`)
		p.x.Click(t, p.approved+"/signin")
		switch view {
		case "list-window":
			p.shows(t, "unfilled")
			p.window(t, view)
		case "window":
			p.change(t, "")
			p.window(t, view)
		}
		p.generate(t, view)
		approve(t)
		eventually(t, "the account", func() bool { return p.stored(t, view) != nil })
		made := p.generated(t, view, vault.GeneratedLength)
		p.left(t, id, "confirm", view+"@example.com", made, made)
		p.closes(t)
		if got := p.stored(t, view).Page; got != p.approved+"/signin" {
			t.Fatalf("%s: the page to open is %q", view, got)
		}
	}
}

// TestPersonChangesPassword has a new password saved and filled, with the old
// one, into the form that changes it.
func TestPersonChangesPassword(t *testing.T) {
	p := newRecorded(t)
	id := p.x.OpenTab(t, p.approved+"/change")
	opens := p.approved + "/login"
	p.save(t, vault.Account{
		Alias: alias, Origins: []string{p.approved}, Username: username, Password: password, Page: opens,
	})

	// Declined: the password and the page stay.
	p.visit(t, id, "/change", "")
	p.changePassword(t, alias)
	question(t)
	answer(t, false)
	p.shows(t, "The change was not confirmed")
	if got := p.stored(t, alias); got.Password != password ||
		strings.Trim(p.x.Eval(t, id, chrometest.Values), `[]",`) != "" {
		t.Fatal("a declined change saved or filled")
	}

	// Three unmarked inputs are refused before anything is saved, and the old
	// password is in none.
	p.visit(t, id, "/change", unmarkAll)
	p.changePassword(t, alias)
	p.shows(t, "acred cannot tell which new password field to fill")
	notAsked(t)
	if got := p.x.Eval(t, id, chrometest.Values); strings.Trim(got, `[]",`) != "" || p.stored(t, alias).Password != password {
		t.Fatalf("values = %s", got)
	}

	// So is a current password marked as a new one, and one that cannot be filled.
	for _, tc := range []struct{ prepare, said string }{
		{`document.querySelector("[name=current]").autocomplete = "new-password"`,
			"acred cannot tell which"},
		{`document.querySelector("[name=current]").readOnly = true`,
			"The current password field cannot be filled"},
	} {
		p.visit(t, id, "/change", tc.prepare)
		p.changePassword(t, alias)
		p.shows(t, tc.said)
		notAsked(t)
		if got := p.x.Eval(t, id, chrometest.Values); strings.Trim(got, `[]",`) != "" || p.stored(t, alias).Password != password {
			t.Fatalf("%s: values = %s", tc.prepare, got)
		}
	}

	// One approval saves, and covers the fill where the setting asks for one.
	configureHost(t, "confirm", "confirm")
	p.visit(t, id, "/change", "")
	p.changePassword(t, alias)
	want := []string{"password"}
	if asked := approve(t); asked.Operation != confirm.Edit || !slices.Equal(asked.Changed, want) {
		t.Fatalf("asked %+v", asked)
	}
	p.closes(t)
	made := p.generated(t, alias, vault.GeneratedLength)
	p.left(t, id, "username", "", password, made, made)
	notAsked(t)
	if got := p.stored(t, alias).Page; got != opens {
		t.Fatalf("the page to open is %q", got)
	}
	if previous := p.stored(t, alias).Previous; len(previous) != 1 || previous[0].Password != password {
		t.Fatal("the old password is not kept")
	}

	// Where the save asks nothing, the fill does. Declined, the new password is
	// saved, and the old one can be put back.
	configureHost(t, "allow", "confirm")
	p.visit(t, id, "/change", "")
	p.changePassword(t, alias)
	if asked := question(t); asked.Operation != confirm.Fill {
		t.Fatalf("asked %+v", asked)
	}
	answer(t, false)
	p.shows(t, "The new password is saved, but the fill was not approved", "Fill again", "Restore old password")
	next := p.generated(t, alias, vault.GeneratedLength)
	if got := p.x.Eval(t, id, chrometest.Values); strings.Trim(got, `[]",`) != "" {
		t.Fatalf("values = %s", got)
	}
	p.pressButton(t, "Restore old password")
	p.shows(t, "Old password restored")
	if p.stored(t, alias).Password != made {
		t.Fatal("the old password was not put back")
	}
	p.untold(t, made, next)
}

// TestPersonFillsAgainAfterAChange changes a password whose page takes the form
// away: while the person is asked, and during the fill.
func TestPersonFillsAgainAfterAChange(t *testing.T) {
	p := newRecorded(t)
	id := p.x.OpenTab(t, p.approved+"/change")
	p.visit(t, id, "/change", "")
	p.changePassword(t, alias)
	question(t)
	p.formGone(t, id)
	answer(t, true)
	p.shows(t, "The page changed before the save, so nothing was saved; try again.")
	notAsked(t)
	if got := p.stored(t, alias); got.Password != password || len(got.Previous) != 0 {
		t.Fatal("changed the password for a page that cannot be filled")
	}

	// The page sends what it has of the new password, and hides its form: the
	// site may have taken it, which is said before the old one is offered back.
	p.visit(t, id, "/change", `window.form = document.forms[0];
		form.querySelector("[autocomplete=new-password]").addEventListener("input", () => {
			fetch(location.href);
			form.style.display = "none";
		}, { once: true })`)
	p.changePassword(t, alias)
	approve(t)
	p.shows(t, "The new password is saved, but", "the site may have the new password", "Fill again",
		"Restore old password")
	made := p.generated(t, alias, vault.GeneratedLength)
	p.x.Eval(t, id, `function () { form.style.display = ""; form.reset() }`)

	// Under deny, what was saved is not filled, as nothing new is.
	configureHost(t, "deny", "allow")
	p.pressButton(t, "Fill again")
	p.shows(t, "extension.save to deny", "Fill again")
	notAsked(t)
	if got := p.x.Eval(t, id, chrometest.Values); strings.Trim(got, `[]",`) != "" {
		t.Fatalf("values = %s", got)
	}

	// "Change password" fills the one that was not filled, and makes no other.
	// The question says that the old one goes into the page too.
	configureHost(t, "confirm", "allow")
	p.changePassword(t, alias)
	if asked := approve(t); asked.Operation != confirm.Fill || !asked.Previous {
		t.Fatalf("asked %+v", asked)
	}
	p.left(t, id, "username", "", password, made, made)
	if got := p.stored(t, alias); got.Password != made || len(got.Previous) != 1 {
		t.Fatal("made another password")
	}
	p.untold(t, made)

	// Choosing the account fills what was not filled, so another is made next.
	p.visit(t, id, "/change", takesAway)
	p.changePassword(t, alias)
	approve(t)
	p.shows(t, "The new password is saved, but", "Restore old password")
	unset := p.stored(t, alias).Password
	// The site refuses it and shows its form again, so it is kept.
	p.visit(t, id, "/login", "")
	p.choose(t, alias)
	p.closes(t)
	p.visit(t, id, "/change", takesAway)
	p.changePassword(t, alias)
	approve(t)
	p.shows(t, "The new password is saved, but", "Restore old password")
	if p.stored(t, alias).Password != unset {
		t.Fatal("forgot a password the site refused")
	}

	// One it took is the site's, so another is made next.
	p.app.Password = unset
	p.visit(t, id, "/login", "")
	p.choose(t, alias)
	p.closes(t)
	p.visit(t, id, "/change", "")
	p.changePassword(t, alias)
	approve(t)
	p.closes(t)
	if p.stored(t, alias).Password == unset {
		t.Fatal("filled the same password again, and made none")
	}

	// With the host gone, it is not known how far a change got.
	p.visit(t, id, "/change", "")
	p.changePassword(t, alias)
	question(t)
	if err := syscall.Kill(hostProcess(t, os.Getenv("HOME")), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	p.shows(t, "The connection to acred was lost", "the site may have the new password")
}

// TestPersonChangesTwoPasswordsInTurn presses "Change password" for two accounts
// in turn on a page that never takes them: each keeps the one it made, and the
// one the site has.
func TestPersonChangesTwoPasswordsInTurn(t *testing.T) {
	p := newRecorded(t)
	p.save(t, vault.Account{Alias: "second", Origins: []string{p.approved}, Username: "second", Password: password})
	id := p.x.OpenTab(t, p.approved+"/change")
	made := map[string]string{}
	for range 7 {
		for _, name := range []string{alias, "second"} {
			p.visit(t, id, "/change", takesAway)
			p.changePassword(t, name)
			approve(t)
			p.shows(t, "The new password is saved, but", "Restore old password")
			got := p.stored(t, name)
			if made[name] == "" {
				made[name] = got.Password
			}
			if got.Password != made[name] || len(got.Previous) != 1 || got.Previous[0].Password != password {
				t.Fatalf("%q made another password", name)
			}
		}
	}
}

// TestPersonChangesPasswordInAWindow has the window that the popup opens act on
// the tab it was opened from, and offer there what was saved and not filled.
func TestPersonChangesPasswordInAWindow(t *testing.T) {
	// With access to the host, which the browser keeps when the tab comes back.
	p := newRecorded(t, "http://127.0.0.1/*")
	id := p.x.OpenTab(t, p.approved+"/change")
	p.visit(t, id, "/change", "")
	p.shows(t, alias)
	p.window(t, "list-window")

	// A tab that has left the page is refused, and nothing is saved.
	popup := p.x.Popup(t)
	eventually(t, "the account", func() bool {
		return p.x.Eval(t, popup, fmt.Sprintf(`function () {
			if (document.getElementById("account").hidden) document.querySelector(%q)?.click();
			return document.getElementById("change").checkVisibility();
		}`, fmt.Sprintf("[aria-label=%q]", "Open "+alias))) == "true"
	})
	p.goTo(t, id, p.unapproved+"/login")
	p.changePassword(t, alias)
	p.shows(t, "The tab left the page acred was opened on, so nothing was saved.")
	notAsked(t)
	p.goTo(t, id, p.approved+"/change")
	p.changePassword(t, alias)
	approve(t)
	p.closes(t)
	made := p.generated(t, alias, vault.GeneratedLength)
	p.left(t, id, "username", "", password, made, made)

	// A window that holds only the form becomes one that has the offers.
	p.visit(t, id, "/register", takesAway)
	p.change(t, "")
	p.window(t, "window")
	p.generate(t, "unfilled")
	approve(t)
	p.shows(t, "The new password is saved, but", "Fill again")
	second := p.generated(t, "unfilled", vault.GeneratedLength)
	p.formBack(t, id)
	p.pressButton(t, "Fill again")
	approve(t)
	p.left(t, id, "confirm", "unfilled@example.com", second, second)
	p.closes(t)
}
