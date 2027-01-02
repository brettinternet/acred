//go:build browser

// The extension as a client: what a person lists and fills from it.
package e2e_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/vault"
)

// person is a test browser whose extension has access to no site unless given
// one, so that only the person's click, shortcut, or menu item can reach a tab.
type person struct {
	*env
	x     chrometest.Extension
	store *vault.Service
}

func newPerson(t *testing.T, granted ...string) person {
	t.Helper()
	return newPersonWith(t, func() chrometest.Extension { return chrometest.StartExtension(t, granted...) })
}

// newPersonWith is newPerson with a browser that start runs.
func newPersonWith(t *testing.T, start func() chrometest.Extension) person {
	t.Helper()
	e := newEnv(t)
	t.Chdir(t.TempDir())
	x := start()
	store, err := vault.Open(chrometest.HostStore())
	if err != nil {
		t.Fatal(err)
	}
	p := person{env: e, x: x, store: &vault.Service{Store: store}}
	p.save(t, vault.Account{
		Alias: alias, Origins: []string{e.approved}, Username: username, Password: password, TOTP: &e.totp,
		Values: map[string]string{"tenantid": "acme-corp"}, SecretValues: map[string]string{"badgecode": "4711-4711"},
	})
	p.save(t, vault.Account{Alias: "elsewhere", Origins: []string{"https://example.com"}, Password: password})
	return p
}

func (p person) save(t *testing.T, account vault.Account) {
	t.Helper()
	account.CreatedVia = vault.CreatedViaCLI
	if err := p.store.Save(t.Context(), account, false); err != nil {
		t.Fatal(err)
	}
}

// says waits for the popup, its form, or the settings to show a failure that
// reads exactly as said, so with no code and no more of a name than it has.
func (p person) says(t *testing.T, said string) {
	t.Helper()
	popup := p.x.Popup(t)
	var got string
	eventually(t, "the popup to say "+said, func() bool {
		got = p.x.Eval(t, popup, `function () {
			return [...document.querySelectorAll(".bad:not(button)")].find((e) => e.checkVisibility())?.textContent ?? ""
		}`)
		return got == fmt.Sprintf("%q", said)
	})
}

// shows waits for the popup to show every one of the texts, and returns it all.
func (p person) shows(t *testing.T, texts ...string) (shown string) {
	t.Helper()
	popup := p.x.Popup(t)
	eventually(t, "the popup to show "+strings.Join(texts, ", "), func() bool {
		if json.Unmarshal([]byte(p.x.Eval(t, popup, `function () { return document.body.innerText }`)), &shown) != nil {
			return false // between two pages
		}
		for _, text := range texts {
			if !strings.Contains(shown, text) {
				return false
			}
		}
		return true
	})
	return shown
}

func (p person) choose(t *testing.T, name string) {
	t.Helper()
	popup := p.x.Popup(t)
	eventually(t, "the account "+name, func() bool {
		return p.x.Eval(t, popup, fmt.Sprintf(`function () {
			const name = [...document.querySelectorAll("#accounts b")].find((b) => b.textContent === %q);
			name?.closest("button").click();
			return !!name;
		}`, name)) == "true"
	})
}

// press sends a key to a page of the extension, as the person's keyboard does.
func (p person) press(t *testing.T, page, key string) {
	t.Helper()
	codes := map[string]int{"Tab": 9, "Enter": 13, " ": 32, "ArrowUp": 38, "ArrowDown": 40}
	text := map[string]string{"Enter": "\r", " ": " "}[key]
	for _, kind := range []string{"keyDown", "keyUp"} {
		p.x.Command(t, page, "Input.dispatchKeyEvent", map[string]any{
			"type": kind, "key": key, "windowsVirtualKeyCode": codes[key], "text": text,
		})
	}
}

// focused waits for the popup's keyboard focus to be on an account.
func (p person) focused(t *testing.T, name string) {
	t.Helper()
	popup := p.x.Popup(t)
	eventually(t, "the focus on "+name, func() bool {
		return p.x.Eval(t, popup, `function () { return document.activeElement.querySelector("b")?.textContent }`) ==
			fmt.Sprintf("%q", name)
	})
}

// closes waits for the popup to close by itself.
func (p person) closes(t *testing.T) {
	t.Helper()
	eventually(t, "the popup to close", func() bool { return !p.x.PopupOpen(t) })
}

func (p person) goTo(t *testing.T, id, address string) {
	t.Helper()
	p.x.Eval(t, id, fmt.Sprintf(`function () { location.href = %q }`, address))
	p.at(t, id, address)
}

func (p person) at(t *testing.T, id, address string) {
	t.Helper()
	eventually(t, "the tab at "+address, func() bool {
		return p.x.Eval(t, id, `function () { return document.readyState === "complete" && location.href }`) ==
			fmt.Sprintf("%q", address)
	})
}

// shortcut presses the fill shortcut. No headless browser delivers a key to an
// extension's command, so the worker's listener is dispatched to; the access the
// key would give must come from an earlier click.
func (p person) shortcut(t *testing.T) {
	t.Helper()
	p.x.Worker(t, `chrome.commands.onCommand.dispatch("fill")`)
}

func (p person) badge(t *testing.T, want string) {
	t.Helper()
	eventually(t, "the badge "+want, func() bool {
		var got string
		if err := json.Unmarshal([]byte(p.x.Worker(t, `chrome.action.getBadgeText({})`)), &got); err != nil {
			t.Fatal(err)
		}
		return got == want
	})
}

// socketRefused requires that the socket reaches nothing of the tab.
func (p person) socketRefused(t *testing.T, tab string) {
	t.Helper()
	pages, err := p.x.Client.Pages(t.Context())
	if err != nil || len(pages) != 0 {
		t.Fatalf("socket Pages = %v, %v", pages, err)
	}
	realm, err := p.x.Client.Open(t.Context(), tab)
	if !acrederr.IsCode(err, acrederr.NotPermitted) {
		if err == nil {
			_ = realm.Close()
		}
		t.Fatalf("socket Open = %v, want %s", err, acrederr.NotPermitted)
	}
}

func (p person) activeTab(t *testing.T) string {
	t.Helper()
	var id string
	got := p.x.Worker(t, `chrome.tabs.query({active: true, lastFocusedWindow: true}).then(([tab]) => String(tab.id))`)
	if err := json.Unmarshal([]byte(got), &id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestPersonFillsFromThePopup signs in over two steps, with Enter and with a click.
func TestPersonFillsFromThePopup(t *testing.T) {
	p := newPerson(t)
	login, totpPage := p.approved+"/login", p.approved+"/totp"
	id := p.x.OpenTab(t, login)

	p.x.Click(t, login)
	shown := p.shows(t, alias, username, p.approved, "TOTP")
	for _, hidden := range []string{password, seed, "tenantid", "acme-corp", "badgecode", "4711-4711"} {
		if strings.Contains(shown, hidden) {
			t.Fatalf("the popup shows %q: %s", hidden, shown)
		}
	}
	// The click's access to the tab is not the socket's.
	tab := p.activeTab(t)
	p.socketRefused(t, tab)

	// Site access is asked for by the checkbox, during the key press. The prompt
	// itself cannot be answered headless.
	popup := p.x.Popup(t)
	p.x.EvalMain(t, popup, `(() => {
		chrome.permissions.request = async ({ origins }) => {
			document.title = JSON.stringify([origins, navigator.userActivation.isActive]);
			return false;
		};
		document.getElementById("allowed").focus();
	})()`)
	p.press(t, popup, " ")
	eventually(t, "the site access asked for", func() bool {
		return p.x.Eval(t, popup, `function () { return [document.title, document.getElementById("allowed").checked] }`) ==
			fmt.Sprintf("[%q,false]", fmt.Sprintf("[[%q],true]", p.approved+"/*"))
	})
	p.x.ClosePopup(t)

	// Enter fills the first account, and a fill that succeeds closes the popup.
	p.x.Click(t, login)
	p.focused(t, alias)
	p.press(t, p.x.Popup(t), "Enter")
	p.closes(t)
	p.at(t, id, p.approved+"/home")
	if len(accepted(p.app, "/login")) != 1 || len(accepted(p.app, "/totp")) != 1 {
		t.Fatalf("posts = %v", p.app.Posts())
	}

	// A code has been used, so this fill waits for the next: the popup may close,
	// the fill goes on, and the button says that it succeeded, for a moment.
	p.x.ClosePopup(t)
	p.goTo(t, id, totpPage)
	p.x.Click(t, totpPage)
	p.choose(t, alias)
	p.shows(t, "Filling…")
	p.socketRefused(t, tab)
	p.x.ClosePopup(t)
	// The code is sent first, and acred then looks for a password page.
	p.at(t, id, p.approved+"/home")
	p.badge(t, "✓")
	p.badge(t, "")
	p.x.Click(t, p.approved+"/home")
	p.shows(t, alias)
	// The access ended with the fill, and the socket never had it.
	p.socketRefused(t, tab)

	// With nothing acred can press, as without a form or while the button stays
	// disabled, it fills and leaves the rest to the person.
	for _, address := range []string{p.approved + "/formless", login} {
		p.x.ClosePopup(t)
		p.goTo(t, id, address)
		p.x.Eval(t, id, `function () { if (document.forms.length) document.querySelector("button").disabled = true }`)
		posts := len(p.app.Posts())
		p.x.Click(t, address)
		p.choose(t, alias)
		p.closes(t)
		want := fmt.Sprintf("[%q,%q]", username, password)
		if got := p.x.Eval(t, id, chrometest.Values); got != want || len(p.app.Posts()) != posts {
			t.Fatalf("%s holds %s, want %s; posts = %v", address, got, want, p.app.Posts())
		}
	}
	p.x.Click(t, login)
	p.shows(t, alias)
	p.noSecrets(t, p.x.Eval(t, p.x.Popup(t), `function () { return document.body.innerHTML }`))

	// The click's access ends where the sign-in moves to another origin, and the
	// popup says to click again.
	p.x.ClosePopup(t)
	p.goTo(t, id, p.approved+"/away")
	p.x.Click(t, p.approved+"/away")
	p.choose(t, alias)
	p.shows(t, "acred has no access to what the browser shows now")
}

// TestPopupUsernames shows each username under its name, once where they are the
// same, keeps the row's height without one or with a long one, and shows the
// characters of a name or username that would hide or reorder it.
func TestPopupUsernames(t *testing.T) {
	p := newPerson(t)
	p.save(t, vault.Account{Alias: "bob", Origins: []string{p.approved}, Username: "bob", Password: password})
	p.save(t, vault.Account{Alias: "bare", Origins: []string{p.approved}, Password: password})
	p.save(t, vault.Account{Alias: "cmd", Origins: []string{p.approved}, UsernameCommand: "false"})
	p.save(t, vault.Account{Alias: "markup", Origins: []string{p.approved}, Username: "<img src=x>"})
	long := strings.Repeat("long", 30) + "@example.com"
	p.save(t, vault.Account{Alias: "long", Origins: []string{p.approved}, Username: long, Password: password})
	p.save(t, vault.Account{Alias: "rtl", Origins: []string{p.approved}, Username: "مستخدم", Password: password})
	p.save(t, vault.Account{Alias: "spoof", Origins: []string{p.approved}, Username: "a\u202eb\u200bc", Password: password})
	// A name as an earlier build could store it.
	meta, secret, err := p.store.Store.Get(t.Context(), alias)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.store.Store.Put(t.Context(), "old\u202ename", meta, secret); err != nil {
		t.Fatal(err)
	}
	login := p.approved + "/login"
	p.x.OpenTab(t, login)
	p.x.Click(t, login)
	p.shows(t, username, "from a command", "<img src=x>")
	popup := p.x.Popup(t)
	got := p.x.Eval(t, popup, `function () {
		return [...document.querySelectorAll("#accounts li > button:first-child")]
			.map((row) => [[...row.querySelectorAll("b, .under")].map((e) => e.innerText).filter(Boolean).join("\n"), row.offsetHeight])
	}`)
	want := fmt.Sprintf(`[["bare",48],["bob",48],["cmd\nfrom a command",48],["long\n%s",48],["markup\n<img src=x>",48],["oldU+202Ename\n%s",48],["rtl\nمستخدم",48],["site\n%s",48],["spoof\naU+202EbU+200Bc",48]]`, long, username, username)
	var rows, wanted any
	if json.Unmarshal([]byte(got), &rows) != nil || json.Unmarshal([]byte(want), &wanted) != nil ||
		fmt.Sprint(rows) != fmt.Sprint(wanted) {
		t.Fatalf("rows = %s, want %s", got, want)
	}
	// Cut on the screen, and whole on hover.
	if got := p.x.Eval(t, popup, fmt.Sprintf(`function () {
		const name = [...document.querySelectorAll("#accounts .quiet")].find((e) => e.title === %q);
		return !!name && name.scrollWidth > name.clientWidth;
	}`, long)); got != "true" {
		t.Fatalf("the long username is not cut with the whole in its title: %s", got)
	}
	got = p.x.Eval(t, popup, `function () {
		return [document.querySelector('.quiet[title^="a⟨"]').title,
			document.querySelector('[aria-label^="Open old"]').ariaLabel]
	}`)
	var strs []string
	if json.Unmarshal([]byte(got), &strs) != nil ||
		!slices.Equal(strs, []string{"a⟨U+202E⟩b⟨U+200B⟩c", "Open old⟨U+202E⟩name"}) {
		t.Fatalf("title and accessible name = %s", got)
	}
	// What is sent back to the host is the name as it is stored.
	p.choose(t, "oldU+202Ename")
	p.closes(t)
}

// TestPersonShortcutAndRefusal covers one account, several, none, and an origin
// the account may not be filled on.
func TestPersonShortcutAndRefusal(t *testing.T) {
	p := newPerson(t)
	login := p.approved + "/login"
	id := p.x.OpenTab(t, login)
	commands := p.x.Worker(t, `chrome.commands.getAll()`)
	if !strings.Contains(commands, `"name":"fill"`) || strings.Contains(commands, `"name":"fill","shortcut":""`) {
		t.Fatalf("commands = %s", commands)
	}

	// One account fits: the shortcut fills at once, and opens nothing.
	p.x.Click(t, login)
	p.x.Popup(t)
	p.x.ClosePopup(t)
	p.shortcut(t)
	p.badge(t, "✓")
	p.at(t, id, p.approved+"/home")
	if p.x.PopupOpen(t) {
		t.Fatal("the shortcut opened the popup for one account")
	}

	// Several: it opens the list and fills nothing.
	p.save(t, vault.Account{Alias: "second", Origins: []string{p.approved}, Username: "bob", Password: password})
	p.goTo(t, id, login)
	posts := len(p.app.Posts())
	p.shortcut(t)
	p.shows(t, alias, "second")
	popup := p.x.Popup(t)
	p.focused(t, "second")
	p.press(t, popup, "ArrowDown")
	p.focused(t, alias)
	p.press(t, popup, "ArrowUp")
	p.focused(t, "second")
	if got := p.x.Eval(t, id, chrometest.Values); got != `["",""]` || len(p.app.Posts()) != posts {
		t.Fatalf("values = %s, posts = %v", got, p.app.Posts())
	}
	p.x.ClosePopup(t)

	// None, on an origin of no account: the other port of the application.
	other := p.unapproved + "/login"
	p.goTo(t, id, other)
	p.x.Click(t, other)
	p.shows(t, "No accounts", "Other accounts", "second", "elsewhere")
	// Only the extension's own page can ask for an account that was not listed.
	popup = p.x.Popup(t)
	p.x.EvalMain(t, popup, fmt.Sprintf(`chrome.runtime.sendMessage({op: "fill", alias: %q})`, alias))
	p.badge(t, "!")
	p.x.ClosePopup(t)
	p.x.Click(t, other)
	p.says(t, alias+": this account is not for this site.")
	if len(p.app.Posts()) != posts {
		t.Fatalf("posts = %v", p.app.Posts())
	}

	// The tab leaves the listed page before the choice.
	p.x.ClosePopup(t)
	p.goTo(t, id, login)
	p.x.Click(t, login)
	p.shows(t, alias)
	p.goTo(t, id, other)
	p.choose(t, alias)
	p.says(t, "The tab left the page the accounts were listed for; nothing was filled.")
	p.focused(t, alias)
	p.badge(t, "")
	if got := p.x.Eval(t, id, chrometest.Values); strings.Trim(got, `[]",`) != "" || len(p.app.Posts()) != posts {
		t.Fatalf("values = %s, posts = %v", got, p.app.Posts())
	}

	// The shortcut names no account, and the popup opens where no row does.
	p.x.ClosePopup(t)
	p.save(t, vault.Account{Alias: "third", Origins: []string{p.unapproved}, PasswordCommand: "exit 3"})
	p.goTo(t, id, other)
	p.x.Click(t, other)
	p.shows(t, "third")
	p.x.ClosePopup(t)
	p.shortcut(t)
	p.badge(t, "!")
	p.goTo(t, id, login)
	p.x.Click(t, login)
	p.says(t, "third: the password command failed: exit status 3.")
	p.goTo(t, id, other)

	// A store the host cannot use is reported with its code and message.
	p.x.ClosePopup(t)
	p.save(t, vault.Account{Alias: "third", Origins: []string{p.unapproved}, Password: password})
	chrometest.BreakHostStore(t)
	p.x.Click(t, other)
	p.shows(t, "The store directory", "is open to group or others; run chmod 700 ")
}

// menu chooses "Sign in with acred" of the right-click menu. No headless browser
// opens that menu, so as for the shortcut the worker's listener is dispatched to.
func (p person) menu(t *testing.T) {
	t.Helper()
	p.x.Worker(t, `chrome.contextMenus.onClicked.dispatch({ menuItemId: "fill", editable: true })`)
}

// TestPersonSignsInFromTheMenu covers what the menu does not share with the
// shortcut: its item, what it asks of the browser, and the listener of a click.
func TestPersonSignsInFromTheMenu(t *testing.T) {
	p := newPerson(t)
	// Made again, as at an update, when the browser may still have it.
	item := p.x.Worker(t, `new Promise((resolve) => {
		const create = chrome.contextMenus.create;
		chrome.contextMenus.create = (item) => {
			chrome.contextMenus.create = create;
			return create.call(chrome.contextMenus, item, () => resolve([
				item.title, item.contexts, item.documentUrlPatterns, chrome.runtime.lastError?.message ?? "",
			]));
		};
		chrome.runtime.onInstalled.dispatch({ reason: "update" });
	})`)
	if want := `["Sign in with acred",["editable"],["http://*/*","https://*/*"],""]`; item != want {
		t.Fatalf("item = %s, want %s", item, want)
	}
	// The permission of the menu is no site's, and warns of nothing at install.
	warnings := p.x.Worker(t, `(async () => {
		const manifest = chrome.runtime.getManifest();
		const warnings = (permissions) => chrome.management.getPermissionWarningsByManifest(
			JSON.stringify({ ...manifest, permissions }));
		const all = await warnings(manifest.permissions);
		const without = await warnings(manifest.permissions.filter((p) => p !== "contextMenus"));
		return [manifest.permissions.includes("contextMenus"), JSON.stringify(all) === JSON.stringify(without),
			(await chrome.permissions.getAll()).origins];
	})()`)
	if warnings != `[true,true,[]]` {
		t.Fatalf("permission, same warnings, sites = %s", warnings)
	}

	login := p.approved + "/login"
	id := p.x.OpenTab(t, login)
	p.x.Click(t, login)
	p.x.Popup(t)
	p.x.ClosePopup(t)
	p.menu(t)
	p.badge(t, "✓")
	p.at(t, id, p.approved+"/home")
	if p.x.PopupOpen(t) {
		t.Fatal("the menu opened the popup for one account")
	}

	// Several: the popup it opens lists them, and fills the one chosen.
	p.save(t, vault.Account{Alias: "second", Origins: []string{p.approved}, Username: username, Password: password})
	p.goTo(t, id, login)
	posts := len(p.app.Posts())
	p.menu(t)
	p.shows(t, alias, "second")
	if got := p.x.Eval(t, id, chrometest.Values); got != `["",""]` || len(p.app.Posts()) != posts {
		t.Fatalf("values = %s, posts = %v", got, p.app.Posts())
	}
	p.choose(t, "second")
	p.closes(t)
	p.at(t, id, p.approved+"/totp")
}

// TestPopupWithoutAHost opens the popup in a browser that finds no acred, then one
// whose acred ends at once, and then one with it back. The first is known only by the
// browser's words for it.
func TestPopupWithoutAHost(t *testing.T) {
	p := newPerson(t)
	login := p.approved + "/login"
	p.x.OpenTab(t, login)
	manifest := filepath.Join(p.x.Dir, "NativeMessagingHosts", extension.HostName+".json")
	installed, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	names := func(content []byte) {
		t.Helper()
		if err := os.WriteFile(manifest, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	// A rename reconnects, to a host that is found as the manifest now says.
	p.x.InPage(t, `chrome.runtime.sendMessage({op: "rename", name: "chromium"})`)
	p.x.Click(t, login)
	if shown := p.shows(t, "Set up acred", "acred extension install"); strings.Contains(shown, "Retry") {
		t.Fatalf("shown = %s", shown)
	}
	p.x.ClosePopup(t)

	names(extension.HostManifest("/usr/bin/true"))
	p.x.Click(t, login)
	if shown := p.shows(t, "Not connected: ", "Retry"); strings.Contains(shown, "Set up acred") {
		t.Fatalf("shown = %s", shown)
	}
	p.is(t, `document.getElementById("settings").checkVisibility()`)
	names(installed)
	p.x.Eval(t, p.x.Popup(t), `function () { document.getElementById("retry").click() }`)
	p.focused(t, alias)
}

// TestPageCannotFillOrList has a page do all it can against the extension after
// the person's click gave the extension access to it.
func TestPageCannotFillOrList(t *testing.T) {
	p := newPerson(t)
	login := p.approved + "/login"
	id := p.x.OpenTab(t, login)
	p.x.Click(t, login)
	p.shows(t, alias)
	p.x.ClosePopup(t)

	// In the page's own world, where its scripts run.
	p.x.EvalMain(t, id, fmt.Sprintf(`(async () => {
		window.heard = [];
		addEventListener("message", (e) => heard.push(JSON.stringify(e.data)));
		for (const message of [{ op: "list" }, { op: "fill", alias: %[1]q }, { fill: %[1]q }, {}]) {
			postMessage(message, "*");
			for (const name of ["message", "acred", "fill", "list"]) {
				document.dispatchEvent(new CustomEvent(name, { detail: message, bubbles: true }));
				dispatchEvent(new MessageEvent(name, { data: message }));
			}
			try { heard.push(JSON.stringify(await chrome.runtime.sendMessage(%[2]q, message))); } catch {}
			try { chrome.runtime.connect(%[2]q).postMessage(message); } catch {}
		}
		for (const file of ["popup.html", "popup.js", "content.js", "worker.js"]) {
			try { heard.push(await (await fetch(%[3]q + file)).text()); } catch {}
		}
		await new Promise((resolve) => setTimeout(resolve, 500));
	})()`, alias, extension.ID, extension.Origin))
	// What it heard is what it sent itself: no answer, and no page of the extension.
	p.x.EvalMain(t, id, `(() => {
		if (heard.some((h) => /elsewhere|"accounts"|"origins"|"filled"|sendMessage/.test(h))) throw new Error(heard.join());
	})()`)
	if got := p.x.Eval(t, id, chrometest.Values); got != `["",""]` || len(p.app.Posts()) != 0 {
		t.Fatalf("values = %s, posts = %v", got, p.app.Posts())
	}
	if got := p.x.Worker(t, `chrome.action.getBadgeText({})`); got != `""` {
		t.Fatalf("badge = %s", got)
	}
}

// TestContentScriptAsksNothing sends what the popup sends from the isolated world
// of a page, where the extension's own content script runs, and opens the port
// that the extension's pages hear of fills on.
func TestContentScriptAsksNothing(t *testing.T) {
	p := newPerson(t)
	login := p.approved + "/login"
	id := p.x.OpenTab(t, login)
	p.x.Click(t, login)
	p.shows(t, alias)
	p.x.ClosePopup(t)

	answers := p.x.Worker(t, fmt.Sprintf(`chrome.scripting.executeScript({
		target: { tabId: %s },
		args: [%q],
		func: async (alias) => {
			const answers = [];
			for (const message of [{ op: "list" }, { op: "fill", alias }, { op: "rename", name: "taken" }, { op: "state" }]) {
				answers.push((await chrome.runtime.sendMessage(message)) ?? null);
			}
			answers.push(await new Promise((resolve) => {
				const port = chrome.runtime.connect({ name: "progress" });
				port.onMessage.addListener(resolve);
				port.onDisconnect.addListener(() => resolve("refused"));
			}));
			answers.push(await new Promise((resolve) => {
				const port = chrome.runtime.connect({ name: "reveal" });
				port.postMessage({ op: "show", alias, field: "password", saved_at: new Date().toISOString() });
				port.onMessage.addListener(resolve);
				port.onDisconnect.addListener(() => resolve("refused"));
			}));
			return answers;
		},
	}).then(([ran]) => ran.result)`, p.activeTab(t), alias))
	if answers != `[null,null,null,null,"refused","refused"]` {
		t.Fatalf("answers = %s", answers)
	}
	if got := p.x.Worker(t, `chrome.storage.local.get("name").then((kept) => kept.name ?? "")`); got != `""` {
		t.Fatalf("name = %s", got)
	}
	// A fill that had started would be running, or have marked how it ended.
	if !p.quiet(t) {
		t.Fatal("a fill runs, or one marked how it ended")
	}
	if got := p.x.Eval(t, id, chrometest.Values); got != `["",""]` || len(p.app.Posts()) != 0 {
		t.Fatalf("values = %s, posts = %v", got, p.app.Posts())
	}
}

// TestPopupTextSize holds the popup, the form in a window, and the settings to
// the text size of docs/extension-ui.md, which Chrome's stylesheet for an
// extension's pages would shrink to 75%, at the browser's medium font size and
// its very large one, where a message of three lines, in a list that scrolls or
// in the form, hides neither itself nor what has the focus.
func TestPopupTextSize(t *testing.T) {
	p := newPerson(t)
	login := p.approved + "/login"
	p.x.OpenTab(t, login)
	sized := func(view, page, want string) {
		t.Helper()
		var got string
		eventually(t, view+" at "+want, func() bool {
			got = p.x.Eval(t, page, `function () {
				const style = getComputedStyle(document.body);
				return style.fontSize + "/" + Math.round(parseFloat(style.lineHeight)) + "px";
			}`)
			return got == fmt.Sprintf("%q", want)
		})
	}
	p.x.Click(t, login)
	p.shows(t, alias)
	popup := p.x.Popup(t)
	sized("the popup", popup, "15px/20px")
	p.x.Eval(t, popup, `function () {
		document.getElementById("add").click();
		document.getElementById("window").click();
	}`)
	eventually(t, "the form in a window", func() bool {
		return p.x.Eval(t, p.x.Popup(t), `function () { return location.hash !== "" }`) == "true"
	})
	sized("the form in a window", p.x.Popup(t), "15px/20px")
	sized("the settings", p.x.OpenTab(t, extension.Origin+"options.html"), "15px/20px")
	p.x.ClosePopup(t)

	// As the person chooses it in Chrome's settings.
	browser := p.x.OpenTab(t, "chrome://settings/appearance")
	p.x.EvalMain(t, browser,
		`new Promise((done) => chrome.settingsPrivate.setPref("webkit.webprefs.default_font_size", 24, "", done))`)
	for i := range 12 {
		p.save(t, vault.Account{Alias: fmt.Sprintf("more-%02d", i), Origins: []string{p.approved}, Password: password})
	}
	// Last in the list, and refused with a message of three lines.
	p.save(t, vault.Account{
		Alias: "work", Origins: []string{p.approved}, PasswordCommand: "true",
		Tokens: map[string]string{"OP_TOKEN": "op-work"},
	})
	large := login + "?large"
	p.x.OpenTab(t, large)
	// What is not whole in the popup: covered, cut by what scrolls, or outside it.
	hidden := func(selectors string) {
		t.Helper()
		var got string
		eventually(t, "in sight: "+selectors, func() bool {
			got = p.x.Eval(t, popup, fmt.Sprintf(`function () {
				const whole = (e) => {
					const r = e.getBoundingClientRect();
					return [r.top + 1, r.bottom - 1].every((y) => e.contains(document.elementFromPoint(r.left + 20, y)));
				};
				return [...%s].filter((e) => !e || !whole(e)).map((e) => e?.outerHTML);
			}`, selectors))
			return got == `[]`
		})
	}
	focus := func(expression string) {
		t.Helper()
		eventually(t, "the focus on "+expression, func() bool {
			return p.x.Eval(t, popup, `function () { return `+expression+` }`) == "true"
		})
	}
	// By keyboard, as a click() does not focus what it presses, and again and
	// again, since whether a row keeps its focus while it is disabled varies.
	for range 10 {
		p.x.Click(t, large)
		p.shows(t, alias)
		popup = p.x.Popup(t)
		sized("the popup", popup, "22.5px/30px")
		p.focused(t, "more-00")
		for range 13 {
			p.press(t, popup, "ArrowDown")
		}
		p.focused(t, "work")
		p.press(t, popup, "Enter")
		p.shows(t, "its token is not saved")
		focus(`document.activeElement.dataset.alias === "work"`)
		hidden(`[document.activeElement, document.querySelector("#list [role=status]")]`)
		p.x.ClosePopup(t)
	}

	// The form, refused for a second account with a username of the website.
	p.x.Click(t, large)
	p.shows(t, alias)
	popup = p.x.Popup(t)
	p.x.Eval(t, popup, fmt.Sprintf(`function () {
		document.getElementById("add").click();
		const { elements } = document.getElementById("save");
		elements.alias.value = "second";
		elements.username.value = %q;
		elements.password.value = "typed anew";
		elements.totp.focus(); // past "Scan", which not every browser has
	}`, username))
	// Past "Add field" and Agents to "Save".
	for range 3 {
		p.press(t, popup, "Tab")
	}
	focus(`document.activeElement.id === "submit"`)
	p.press(t, popup, "Enter")
	p.shows(t, "Save anyway")
	focus(`document.activeElement.id === "submit"`)
	hidden(`["submit", "other"].map((id) => document.getElementById(id)).concat(document.querySelector("#form [role=status]"))`)
}

// A damaged account takes no other from the popup, which names it.
func TestPopupNamesWhatCannotBeRead(t *testing.T) {
	p := newPerson(t)
	sum := sha256.Sum256([]byte("elsewhere"))
	file := filepath.Join(chrometest.HostStore().Path, hex.EncodeToString(sum[:])+".acred")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// Cut short, it still shows whose it is.
	if err := os.WriteFile(file, data[:len("acred-file-1\n")+4+len("elsewhere")+2], 0o600); err != nil {
		t.Fatal(err)
	}
	login := p.approved + "/login"
	p.x.OpenTab(t, login)
	p.x.Click(t, login)
	p.shows(t, alias, "Cannot read elsewhere. Run acred account list.")
}
