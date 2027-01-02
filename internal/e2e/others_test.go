//go:build browser

// The accounts of other sites in the popup, which open and are never filled.
package e2e_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// eval is what the expression gives in the popup that is open.
func (p person) eval(t *testing.T, expression string) string {
	t.Helper()
	return p.x.Eval(t, p.x.Popup(t), `function () { return `+expression+` }`)
}

// is waits for the expression to be true in the popup.
func (p person) is(t *testing.T, expression string) {
	t.Helper()
	eventually(t, expression, func() bool { return p.eval(t, expression) == "true" })
}

// typed types the text, a key at a time, wherever the popup has the keyboard.
func (p person) typed(t *testing.T, text string) {
	t.Helper()
	popup := p.x.Popup(t)
	for _, r := range text {
		p.x.Command(t, popup, "Input.dispatchKeyEvent",
			map[string]any{"type": "keyDown", "key": string(r), "text": string(r)})
		p.x.Command(t, popup, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": string(r)})
	}
}

// otherRow is the row of another site with the name, in the popup's page.
const otherRow = `[...document.querySelectorAll("#others b")].find((b) => b.textContent === %q)?.closest("button")`

// listed waits for the popup to have the keyboard, as on this site's first
// account or on "Add account".
func (p person) listed(t *testing.T) {
	t.Helper()
	p.is(t, `!!document.activeElement.closest("#accounts, #others, #empty, search")`)
}

// TestPopupOtherSites has a person do all they can with a row of another site,
// which fills nothing, and then adds the site of the tab to that account.
func TestPopupOtherSites(t *testing.T) {
	p := newPerson(t)
	const moved, mover = "moved", "mover@example.com"
	p.save(t, vault.Account{
		Alias: moved, Origins: []string{p.unapproved}, Username: mover, Password: password, TOTP: &p.totp,
		Values: map[string]string{"company": "initech"}, SecretValues: map[string]string{"pin": "4711-4711"},
	})
	before := p.account(t, moved)
	login := p.approved + "/login"
	id := p.x.OpenTab(t, login)
	untouched := func(when string) {
		t.Helper()
		if got := p.x.Eval(t, id, chrometest.Values); got != `["",""]` || len(p.app.Posts()) != 0 || !p.quiet(t) {
			t.Fatalf("%s: values = %s, posts = %v", when, got, p.app.Posts())
		}
	}
	list := func() {
		t.Helper()
		p.x.ClosePopup(t)
		p.x.Click(t, login)
		p.listed(t)
	}
	opened := func(when string) {
		t.Helper()
		// A view gives the username, which the list did not.
		p.shows(t, mover, "Not for "+p.approved, "Add this site")
		untouched(when)
		notAsked(t)
	}

	list()
	shown := p.shows(t, alias, "Other accounts", "elsewhere", "example.com", moved, p.unapproved)
	if strings.Contains(shown, mover) {
		t.Fatalf("the list shows the username of another site's account: %s", shown)
	}
	p.eval(t, fmt.Sprintf(otherRow, moved)+`.click()`)
	opened("click")

	list()
	p.press(t, p.x.Popup(t), "ArrowDown") // past this site's one, to "elsewhere"
	p.press(t, p.x.Popup(t), "ArrowDown")
	p.focused(t, moved)
	p.press(t, p.x.Popup(t), "Enter")
	opened("Enter")

	// Twice, where the second click falls on what the first drew.
	list()
	var at []float64
	rect := p.eval(t, `(({x, y, width, height}) => [x + width / 2, y + height / 2])(`+
		fmt.Sprintf(otherRow, moved)+`.getBoundingClientRect())`)
	if err := json.Unmarshal([]byte(rect), &at); err != nil {
		t.Fatal(err)
	}
	popup := p.x.Popup(t)
	for _, count := range []int{1, 2} {
		for _, kind := range []string{"mousePressed", "mouseReleased"} {
			p.x.Command(t, popup, "Input.dispatchMouseEvent", map[string]any{
				"type": kind, "x": at[0], "y": at[1], "button": "left", "clickCount": count,
			})
		}
	}
	opened("double click")

	// The tab leaves for the account's own site: its row still only opens it.
	list()
	p.goTo(t, id, p.unapproved+"/login")
	p.eval(t, fmt.Sprintf(otherRow, moved)+`.click()`)
	p.shows(t, mover)
	if got := p.x.Eval(t, id, chrometest.Values); strings.Trim(got, `[]",`) != "" || len(p.app.Posts()) != 0 {
		t.Fatalf("navigated: values = %s, posts = %v", got, p.app.Posts())
	}
	// Read again, the list is of another page than the heading names: nothing is
	// said to be not for that.
	p.eval(t, `document.getElementById("close").click()`)
	p.is(t, `!!(`+fmt.Sprintf(otherRow, alias)+`)`)
	p.eval(t, fmt.Sprintf(otherRow, alias)+`.click()`)
	if got := p.shows(t, username, "Sites"); strings.Contains(got, "Not for") {
		t.Fatalf("the account of the site in the heading: %s", got)
	}
	p.goTo(t, id, login)

	// While the person is asked about a value, "Add this site" does nothing.
	list()
	p.eval(t, fmt.Sprintf(otherRow, moved)+`.click()`)
	opened("before a value is asked for")
	p.pushes(t, p.x.Popup(t), "Show password")
	question(t)
	p.is(t, `document.getElementById("add-site").disabled`)
	answer(t, false)
	p.is(t, `!document.getElementById("add-site").disabled`)

	// Adding the site is an edit, which is asked about.
	want := confirm.Change{
		Operation: confirm.Edit, Alias: moved, Origins: []string{p.unapproved, p.approved},
		Added: []string{p.approved},
	}
	asked := func() {
		t.Helper()
		p.eval(t, `document.getElementById("submit").click()`)
		got := question(t)
		got.Fixed = false
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("asked %+v, want %+v", got, want)
		}
		p.shows(t, "Waiting for approval…")
	}
	list()
	p.eval(t, fmt.Sprintf(otherRow, moved)+`.click()`)
	opened("before the question")
	// The form, with the site added, marked new, and nothing saved.
	p.eval(t, `document.getElementById("add-site").click()`)
	p.shows(t, "Edit "+moved, "new")
	notAsked(t)
	asked()
	answer(t, false)
	p.says(t, "The change was not confirmed; nothing was changed.")
	if got := p.account(t, moved); !reflect.DeepEqual(got, before) {
		t.Fatalf("a declined add changed the account: %+v", got)
	}
	asked()
	answer(t, true)
	p.focused(t, moved)
	if got := p.eval(t, `!!document.activeElement.closest("#accounts")`); got != "true" {
		t.Fatal("the account is not among those of this site")
	}
	after := p.account(t, moved)
	expected := before
	expected.Origins = []string{p.unapproved, p.approved}
	expected.SavedAt = after.SavedAt
	if !slices.Equal(after.Origins, expected.Origins) || !reflect.DeepEqual(after, expected) {
		t.Fatalf("after = %+v, want %+v", after, expected)
	}
	p.press(t, p.x.Popup(t), "Enter")
	// The application takes no such username, and shows its form again.
	p.says(t, "The site asked for the password again and may have refused it; look at the page before another try, which could lock the account.")
	eventually(t, "the sign-in of the added account", func() bool {
		posts := p.app.Posts()
		return len(posts) == 1 && posts[0].Form.Get("username") == mover && posts[0].Form.Get("password") == password
	})
}

// TestPopupOpensThePage opens the page of another site's account in a new tab,
// and signs in there only where the site was allowed.
func TestPopupOpensThePage(t *testing.T) {
	for _, tc := range []struct {
		button  string
		granted []string
	}{
		{"Open and sign in", []string{"127.0.0.1"}},
		{"Open site", nil},
	} {
		t.Run(tc.button, func(t *testing.T) {
			p := newPerson(t, tc.granted...)
			page := p.approved + "/login"
			p.save(t, vault.Account{
				Alias: "paged", Origins: []string{p.approved}, Username: username, Password: password, TOTP: &p.totp,
				Page: page,
			})
			away := p.unapproved + "/login"
			id := p.x.OpenTab(t, away)
			p.x.Click(t, away)
			p.listed(t)
			p.eval(t, fmt.Sprintf(otherRow, "paged")+`.click()`)
			p.shows(t, tc.button, page)
			p.is(t, `document.activeElement.id === "open"`)
			p.press(t, p.x.Popup(t), "Enter")
			p.closes(t)
			if tc.granted == nil {
				// The tab is there, and the click on it gives access as on any other.
				eventually(t, "the new tab", func() bool {
					tabs, err := p.x.Chrome.Client.Pages(t.Context())
					i := slices.IndexFunc(tabs, func(tab fill.Page) bool { return tab.URL == page })
					if err != nil || i < 0 {
						return false
					}
					p.at(t, tabs[i].ID, page)
					return true
				})
				p.x.Click(t, page)
				p.listed(t)
				if posts := p.app.Posts(); len(posts) != 0 || !p.quiet(t) {
					t.Fatalf("a site that was not allowed was filled: %v", posts)
				}
				p.choose(t, "paged")
			}
			eventually(t, "the sign-in", func() bool {
				return len(accepted(p.app, "/login")) == 1 && len(accepted(p.app, "/totp")) == 1
			})
			if got := p.x.Eval(t, id, chrometest.Values); strings.Trim(got, `[]",`) != "" {
				t.Fatalf("the tab the popup was on holds %s", got)
			}
		})
	}
}

func (p person) account(t *testing.T, name string) vault.Account {
	t.Helper()
	summary, err := p.store.Lookup(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	account, err := p.store.Reveal(t.Context(), summary)
	if err != nil {
		t.Fatal(err)
	}
	return account
}

// TestPopupSearch searches more than eight accounts by keyboard alone, among
// them names and sites made to mislead, and lists them on a tab with no website.
func TestPopupSearch(t *testing.T) {
	p := newPerson(t)
	save := func(name, site string) {
		t.Helper()
		p.save(t, vault.Account{Alias: name, Origins: []string{site}, Username: "hidden-" + site, Password: password})
	}
	for i := range 5 {
		save(fmt.Sprintf("other-%d", i), fmt.Sprintf("https://host%d.example", i))
	}
	login := p.approved + "/login"
	id := p.x.OpenTab(t, login)
	open := func() {
		t.Helper()
		p.x.ClosePopup(t)
		p.x.Click(t, login)
		p.listed(t)
	}

	// Seven accounts: no search.
	open()
	p.is(t, `document.querySelector("search").hidden`)

	long := "a" + strings.Repeat("long", 15) + "end"
	lookalike := "https://github.com." + strings.Repeat("account-verify.", 6) + "example"
	save(long, lookalike)
	save("github", "https://github.com")
	// A name as an earlier build could store it, and one of right-to-left text.
	meta, secret, err := p.store.Store.Get(t.Context(), "github")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"old\u202ename", "حساب"} {
		if err := p.store.Store.Put(t.Context(), name, meta, secret); err != nil {
			t.Fatal(err)
		}
	}

	open()
	p.is(t, `!document.querySelector("search").hidden`)
	p.focused(t, alias) // so Enter signs in as before
	if got := p.eval(t, `document.getElementById("query").ariaLabel`); got != `"Search accounts"` {
		t.Fatalf("label = %s", got)
	}
	// Whole, in a popup that does not scroll sideways, and with nothing unseen.
	shown := p.shows(t, long, strings.TrimPrefix(lookalike, "https://"), "oldU+202Ename", "حساب")
	if strings.Contains(shown, "hidden-") {
		t.Fatalf("the list shows a username of another site's account: %s", shown)
	}
	p.is(t, `document.documentElement.scrollWidth <= 380 && `+
		`[...document.querySelectorAll("#others :is(b, small)")].every((e) => e.scrollWidth <= e.clientWidth)`)
	size := p.eval(t, `[document.body.offsetWidth, document.body.offsetHeight]`)
	found := func(text string, count string, names ...string) {
		t.Helper()
		var got string
		want, err := json.Marshal([]any{text, count, append([]string{}, names...), size})
		if err != nil {
			t.Fatal(err)
		}
		eventually(t, fmt.Sprintf("%s to find %v", text, names), func() bool {
			got = p.eval(t, `[document.getElementById("query").value, document.getElementById("found").textContent,`+
				` [...document.querySelectorAll("#list li:not([hidden]) b")].map((b) => b.textContent),`+
				` JSON.stringify([document.body.offsetWidth, document.body.offsetHeight])]`)
			var a, b any
			return json.Unmarshal([]byte(got), &a) == nil && json.Unmarshal(want, &b) == nil && reflect.DeepEqual(a, b)
		})
	}
	// A letter typed on a row goes to the search, which looks in names and sites.
	p.typed(t, "GitH")
	found("GitH", "4 accounts found", long, "github", "oldU+202Ename", "حساب")
	p.is(t, `document.activeElement.id === "query" && document.querySelector(".next b").textContent === `+
		fmt.Sprintf("%q", long))
	popup := p.x.Popup(t)
	escape := func() {
		t.Helper()
		p.x.Command(t, popup, "Input.dispatchKeyEvent",
			map[string]any{"type": "keyDown", "key": "Escape", "windowsVirtualKeyCode": 27})
		p.is(t, `document.getElementById("query").value === ""`)
	}
	escape()
	p.typed(t, "حس")
	found("حس", "1 account found", "حساب")
	escape()
	p.typed(t, "nothing of the sort")
	found("nothing of the sort", "No accounts found")
	p.shows(t, "No accounts found")
	p.press(t, popup, "Enter")
	escape()
	p.typed(t, "host3")
	found("host3", "1 account found", "other-3")
	p.press(t, popup, "ArrowDown")
	p.focused(t, "other-3")
	p.press(t, popup, "ArrowUp")
	p.is(t, `document.activeElement.id === "query"`)
	p.press(t, popup, "Enter")
	p.shows(t, "hidden-https://host3.example", "Not for "+p.approved)
	if got := p.x.Eval(t, id, chrometest.Values); got != `["",""]` || len(p.app.Posts()) != 0 || !p.quiet(t) {
		t.Fatalf("values = %s, posts = %v", got, p.app.Posts())
	}
	// Back, the search and the size are as they were, and a site is found as the
	// account has it.
	p.eval(t, `document.getElementById("close").click()`)
	p.is(t, `document.activeElement.id === "query"`)
	found("host3", "1 account found", "other-3")
	escape()
	p.typed(t, "https://host2.example")
	found("https://host2.example", "1 account found", "other-2")

	// Enter in the search fills an account of this site.
	open()
	p.typed(t, alias)
	p.press(t, p.x.Popup(t), "Enter")
	p.closes(t)
	p.at(t, id, p.approved+"/home")
	p.goTo(t, id, login)

	// A tab with no website has them all, and nothing to add or to fill.
	blank := extension.Origin + "options.html"
	p.x.ClosePopup(t)
	p.x.OpenTab(t, blank)
	p.x.Click(t, blank)
	p.is(t, `document.activeElement.id === "query"`)
	shown = p.shows(t, "Other accounts", alias, "elsewhere", "github")
	for _, left := range []string{"No site to fill", "Add account", "Allow agents"} {
		if strings.Contains(shown, left) {
			t.Fatalf("with no website the popup says %q: %s", left, shown)
		}
	}
	p.is(t, `document.getElementById("add").hidden`)
	popup = p.x.Popup(t)
	p.typed(t, alias)
	p.press(t, popup, "Enter")
	shown = p.shows(t, username)
	if strings.Contains(shown, "Not for") {
		t.Fatalf("shown = %s", shown)
	}
}
