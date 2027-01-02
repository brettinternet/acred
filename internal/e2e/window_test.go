//go:build browser

package e2e_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The list and an account open in a window as the popup showed them, which is
// given nothing that was typed, and fills the tab the popup was on.
func TestOpenInWindow(t *testing.T) {
	// With access to every port of the host, the browser would let the window fill
	// the other site.
	p := newPerson(t, "http://127.0.0.1/*")
	login := p.approved + "/login"
	id := p.x.OpenTab(t, login)
	// opened waits for the window that takes the popup's place, and holds its
	// address to what it may carry.
	opened := func(popup, address string) (page string) {
		t.Helper()
		var got string
		eventually(t, "the window", func() bool {
			page = p.x.Popup(t)
			return page != popup && json.Unmarshal(
				[]byte(p.x.Eval(t, page, `function () { return location.hash }`)), &got) == nil && got != ""
		})
		if !regexp.MustCompile(address).MatchString(got) {
			t.Fatalf("address = %q", got)
		}
		return page
	}
	click := func(page, element string) {
		t.Helper()
		p.x.Eval(t, page, fmt.Sprintf(`function () { document.querySelector(%q).click() }`, element))
	}

	p.x.Click(t, login)
	p.focused(t, alias) // once the list is drawn
	popup := p.x.Popup(t)
	p.x.Eval(t, popup, `function () {
		document.getElementById("query").value = "typed here";
		document.getElementById("list-window").focus();
	}`)
	p.press(t, popup, "Enter") // by keyboard
	window := opened(popup, `^#list=&from=\d+$`)
	p.shows(t, strings.TrimPrefix(p.approved, "https://"), alias, username)
	// The window stays as the tab goes to another site, which it does not fill.
	p.goTo(t, id, p.unapproved+"/login")
	p.choose(t, alias)
	p.says(t, "The tab left the page the accounts were listed for; nothing was filled.")
	p.goTo(t, id, login)
	if p.x.Eval(t, window, `function () { return document.getElementById("list").hidden }`) != "false" {
		t.Fatal("the window closed")
	}
	p.choose(t, alias)
	p.closes(t)
	p.at(t, id, p.approved+"/home")

	p.x.Click(t, p.approved+"/home")
	p.focused(t, alias)
	popup = p.x.Popup(t)
	click(popup, "#accounts button + button")
	p.shows(t, "Username", "Sites")
	click(popup, "#account-window") // by mouse
	window = opened(popup, `^#account=`+alias+`&from=\d+$`)
	p.shows(t, "Username", username, "Sites")
	// It is the popup still: "Back" has the list of the tab it was opened on.
	click(window, "#close")
	p.shows(t, "Allow agents", alias, username)
}

// A window that outlives the browser window it was opened from says so, rather
// than what the browser would.
func TestWindowOutlivesItsBrowserWindow(t *testing.T) {
	p := newScanner(t, "const CODES = {};\n"+readerStandIn)
	login := p.approved + "/login"
	p.x.OpenTab(t, login)
	p.x.Click(t, login)
	p.shows(t, alias)
	popup := p.x.Popup(t)
	p.x.Eval(t, popup, `function () { document.getElementById("list-window").click() }`)
	eventually(t, "the window", func() bool { return p.x.Popup(t) != popup })
	f := form{p, p.x.Popup(t)}
	p.shows(t, alias, username)
	p.x.Worker(t, `chrome.windows.getAll({ windowTypes: ["normal"] })
		.then((all) => Promise.all(all.map((one) => chrome.windows.remove(one.id))))`)

	p.choose(t, alias)
	p.says(t, "The window acred was opened from is closed; open acred on the page to fill.")
	p.x.Eval(t, f.page, `function () { document.querySelector("#accounts button + button").click() }`)
	p.shows(t, "Username", "Sites")
	p.x.Eval(t, f.page, `function () { document.getElementById("edit").click() }`)
	f.scan(t)
	p.says(t, "acred cannot see the page; open acred on it again.")
}

// A list that comes late takes no focus that the person has moved, so that their
// Enter fills nothing, and a held Enter does not save the form it opened.
func TestWindowActsOnOneEnterOnly(t *testing.T) {
	// Holds the list back until the test lets it come.
	p := newScanner(t, `const sent = chrome.runtime.sendMessage.bind(chrome.runtime);
		chrome.runtime.sendMessage = async (request) => {
			if (request.op === "list") await new Promise((come) => (globalThis.come = come));
			return sent(request);
		};`)
	saving(t, "allow")
	login := p.approved + "/login"
	p.x.OpenTab(t, login)
	p.x.Click(t, login)
	popup := p.x.Popup(t)
	eventually(t, "the list asked for", func() bool {
		return p.x.EvalMain(t, popup, `typeof globalThis.come`) == `"function"`
	})
	p.x.Eval(t, popup, `function () { document.getElementById("list-window").focus() }`)
	p.x.EvalMain(t, popup, `globalThis.come()`)
	eventually(t, "the list", func() bool {
		return p.x.Eval(t, popup, `function () { return !!document.querySelector("#accounts b") }`) == "true"
	})
	p.press(t, popup, "Enter")
	var window string
	eventually(t, "the window", func() bool { window = p.x.Popup(t); return window != popup })

	// The form, as a window of it opens with the Enter still held.
	eventually(t, "the held list", func() bool {
		return p.x.EvalMain(t, window, `typeof globalThis.come`) == `"function"`
	})
	p.x.EvalMain(t, window, `globalThis.come()`)
	f := p.change(t, alias)
	p.x.Command(t, f.page, "Input.dispatchKeyEvent", map[string]any{
		"type": "keyDown", "key": "Enter", "windowsVirtualKeyCode": 13, "text": "\r", "autoRepeat": true,
	})
	time.Sleep(500 * time.Millisecond) // a save would have left the form by now
	if p.x.Eval(t, f.page, `function () { return document.getElementById("form").hidden }`) != "false" {
		t.Fatal("the held Enter saved the form")
	}
}
