//go:build browser

package e2e_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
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
	p.shows(t, alias)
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
	p.at(t, id, p.approved+"/totp")

	p.x.Click(t, p.approved+"/totp")
	p.shows(t, alias)
	popup = p.x.Popup(t)
	click(popup, "#accounts button + button")
	p.shows(t, "Username", "Sites")
	click(popup, "#account-window") // by mouse
	window = opened(popup, `^#account=`+alias+`&from=\d+$`)
	p.shows(t, "Username", username, "Sites")
	// It is the popup still: "Back" has the list of the tab it was opened on.
	click(window, "#close")
	p.shows(t, "Settings", alias, username)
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
