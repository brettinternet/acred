//go:build browser

// The extension as a client: what a person lists and fills from it.
package e2e_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/vault"
)

// person is a test browser whose extension has access to no site unless given
// one, so that only the person's click or shortcut can reach a tab.
type person struct {
	*env
	x     chrometest.Extension
	store *vault.Service
}

func newPerson(t *testing.T, granted ...string) person {
	t.Helper()
	e := newEnv(t)
	t.Chdir(t.TempDir())
	x := chrometest.StartExtension(t, granted...)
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

// shows waits for the popup to show every one of the texts, and returns it all.
func (p person) shows(t *testing.T, texts ...string) (shown string) {
	t.Helper()
	popup := p.x.Popup(t)
	eventually(t, "the popup to show "+strings.Join(texts, ", "), func() bool {
		shown = p.x.Eval(t, popup, `function () { return document.body.innerText }`)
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
			const button = [...document.querySelectorAll("#accounts button")].find((b) => b.querySelector("b").textContent === %q);
			button?.click();
			return !!button;
		}`, name)) == "true"
	})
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

// TestPersonFillsFromThePopup signs in over two steps with a click and a choice.
func TestPersonFillsFromThePopup(t *testing.T) {
	p := newPerson(t)
	login, totpPage := p.approved+"/login", p.approved+"/totp"
	id := p.x.OpenTab(t, login)

	p.x.Click(t, login)
	shown := p.shows(t, alias, p.approved, "TOTP")
	for _, hidden := range []string{username, password, seed, "elsewhere", "tenantid", "acme-corp", "badgecode", "4711"} {
		if strings.Contains(shown, hidden) {
			t.Fatalf("the popup shows %q: %s", hidden, shown)
		}
	}
	// The click's access to the tab is not the socket's.
	tab := p.activeTab(t)
	p.socketRefused(t, tab)

	p.choose(t, alias)
	p.shows(t, "site: filled username, password, submitted")
	// The keyboard is where it was.
	eventually(t, "the focus on the account", func() bool {
		return p.x.Eval(t, p.x.Popup(t), `function () { return document.activeElement.querySelector("b")?.textContent }`) == `"site"`
	})
	p.at(t, id, totpPage)
	p.x.ClosePopup(t)
	p.x.Click(t, totpPage)
	p.choose(t, alias)
	p.shows(t, "site: filled totp, submitted")
	p.at(t, id, p.approved+"/home")
	if len(accepted(p.app, "/login")) != 1 || len(accepted(p.app, "/totp")) != 1 {
		t.Fatalf("posts = %v", p.app.Posts())
	}

	// A code has been used, so this fill waits for the next: the popup may close,
	// the fill goes on, and its result is there when it is opened again.
	p.x.ClosePopup(t)
	p.goTo(t, id, totpPage)
	p.x.Click(t, totpPage)
	p.choose(t, alias)
	p.shows(t, "Filling site")
	p.socketRefused(t, tab)
	p.x.ClosePopup(t)
	p.badge(t, "✓")
	p.at(t, id, p.approved+"/home")
	p.x.Click(t, p.approved+"/home")
	p.shows(t, "site: filled totp, submitted")
	p.badge(t, "")
	// The access ended with the fill, and the socket never had it.
	p.socketRefused(t, tab)
	p.noSecrets(t, p.x.Eval(t, p.x.Popup(t), `function () { return document.body.innerHTML }`))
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
	p.at(t, id, p.approved+"/totp")
	if p.x.PopupOpen(t) {
		t.Fatal("the shortcut opened the popup for one account")
	}

	// Several: it opens the list and fills nothing.
	p.save(t, vault.Account{Alias: "second", Origins: []string{p.approved}, Username: "bob", Password: password})
	p.goTo(t, id, login)
	posts := len(p.app.Posts())
	p.shortcut(t)
	p.shows(t, alias, "second")
	if got := p.x.Eval(t, id, chrometest.Values); got != `["",""]` || len(p.app.Posts()) != posts {
		t.Fatalf("values = %s, posts = %v", got, p.app.Posts())
	}
	p.x.ClosePopup(t)

	// None, on an origin of no account: the other port of the application.
	other := p.unapproved + "/login"
	p.goTo(t, id, other)
	p.x.Click(t, other)
	p.shows(t, "No accounts")
	// Only the extension's own page can ask for an account that was not listed.
	popup := p.x.Popup(t)
	p.x.EvalMain(t, popup, fmt.Sprintf(`chrome.runtime.sendMessage({op: "fill", alias: %q})`, alias))
	p.badge(t, "!")
	p.x.ClosePopup(t)
	p.x.Click(t, other)
	p.shows(t, acrederr.OriginNotAllowed)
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
	p.shows(t, acrederr.Navigated+": the tab left")
	p.badge(t, "")
	if got := p.x.Eval(t, id, chrometest.Values); strings.Trim(got, `[]",`) != "" || len(p.app.Posts()) != posts {
		t.Fatalf("values = %s, posts = %v", got, p.app.Posts())
	}

	// A store the host cannot use is reported with its code and message.
	p.x.ClosePopup(t)
	p.save(t, vault.Account{Alias: "third", Origins: []string{p.unapproved}, Password: password})
	chrometest.BreakHostStore(t)
	p.x.Click(t, other)
	p.shows(t, acrederr.StoreDenied)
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
		for (const file of ["popup.html", "popup.js", "worker.js"]) {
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
// of a page, where the extension's own content script runs.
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
			for (const message of [{ op: "list" }, { op: "fill", alias }, { name: "taken" }]) {
				answers.push((await chrome.runtime.sendMessage(message)) ?? null);
			}
			return answers;
		},
	}).then(([ran]) => ran.result)`, p.activeTab(t), alias))
	if answers != `[null,null,null]` {
		t.Fatalf("answers = %s", answers)
	}
	if got := p.x.Worker(t, `chrome.storage.local.get("name").then((kept) => kept.name ?? "")`); got != `""` {
		t.Fatalf("name = %s", got)
	}
	// A fill that had started would be running, or have marked how it ended.
	if got := p.x.Worker(t, `chrome.action.getBadgeText({}).then((text) => [text, filling ?? null])`); got != `["",null]` {
		t.Fatalf("badge and fill = %s", got)
	}
	if got := p.x.Eval(t, id, chrometest.Values); got != `["",""]` || len(p.app.Posts()) != 0 {
		t.Fatalf("values = %s, posts = %v", got, p.app.Posts())
	}
}
