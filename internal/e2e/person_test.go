//go:build browser

// A fill that a person starts, and the same pages as an agent's fill.
package e2e_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/vault"
)

// left waits for a fill that was not submitted to have ended: the inputs hold
// values, the input named next has the focus, the toolbar button shows nothing,
// and nothing was posted.
func (p person) left(t *testing.T, tab, next string, values ...string) {
	t.Helper()
	want, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, fmt.Sprintf("%s with the focus on %q", want, next), func() bool {
		return p.x.Eval(t, tab, chrometest.Values) == string(want) &&
			p.x.Eval(t, tab, `function () { return document.activeElement.name }`) == fmt.Sprintf("%q", next) &&
			p.quiet(t)
	})
	if posts := p.app.Posts(); len(posts) != 0 {
		t.Fatalf("posts = %v", posts)
	}
}

// quiet reports whether the toolbar button shows nothing, and the worker tells of
// nothing that runs or failed.
func (p person) quiet(t *testing.T) bool {
	t.Helper()
	return p.x.InPage(t, `Promise.all([chrome.action.getBadgeText({}), chrome.runtime.sendMessage({op: "state"})])
		.then(([text, { running, failure }]) => [text, running ?? null, failure ?? null])`) == `["",null,null]`
}

// TestPersonFillsWhatIsAllowed fills the pages that acred cannot submit, and one
// that hides inputs from people, which it still submits.
func TestPersonFillsWhatIsAllowed(t *testing.T) {
	p := newPerson(t)
	register := p.approved + "/register"
	id := p.x.OpenTab(t, register)

	// One account fits, so the shortcut fills it. With nothing left empty, the
	// cursor goes on the last input filled.
	p.x.Click(t, register)
	p.x.Popup(t)
	p.x.ClosePopup(t)
	p.shortcut(t)
	p.left(t, id, "confirm", username, password, password)

	p.save(t, vault.Account{Alias: "plain", Origins: []string{p.approved}, Username: username, Password: password})
	for _, tc := range []struct {
		path, next string
		values     []string
	}{
		{"/register", "confirm", []string{username, password, password}},
		{"/change", "password", []string{username, password, "", ""}},
		{"/combined", "code", []string{username, password, ""}},
		{"/login/account", "account", []string{"", username, password}},
	} {
		p.x.ClosePopup(t)
		p.goTo(t, id, p.unapproved+"/") // a new document, so no value is left over
		p.goTo(t, id, p.approved+tc.path)
		p.x.Click(t, p.approved+tc.path)
		p.choose(t, "plain")
		p.closes(t)
		p.left(t, id, tc.next, tc.values...)
		p.x.Command(t, id, "Input.insertText", map[string]any{"text": "typed"})
		if got := p.x.Eval(t, id, `function () { return document.activeElement.value }`); !strings.Contains(got, "typed") {
			t.Fatalf("%s: typing gave %s", tc.path, got)
		}
	}

	// A text input before the current password that is no username is left alone.
	fresh := func(path string) {
		p.x.ClosePopup(t)
		p.goTo(t, id, p.unapproved+"/")
		p.goTo(t, id, p.approved+path)
	}
	choose := func(path string) {
		p.x.Click(t, p.approved+path)
		p.choose(t, "plain")
		p.closes(t)
	}
	fresh("/change")
	p.x.Eval(t, id, `function () {
		document.querySelector("label").outerHTML = '<label>Full name <input name="full_name" value="Ann"></label>';
	}`)
	choose("/change")
	p.left(t, id, "password", "Ann", password, "", "")

	// So is it where the new password's inputs have no mark.
	fresh("/change")
	p.x.Eval(t, id, unmarkNew)
	choose("/change")
	p.left(t, id, "password", username, password, "", "")

	// Where the site marks no input for the username, a form that sets a
	// password gets none, and the cursor goes on the first empty input. A new
	// password input is never left empty beside one that was filled.
	for _, tc := range []struct {
		form, next string
		values     []string
	}{
		{`<input name="email" type="email"><input name="next" type="password" autocomplete="new-password">`,
			"email", []string{"", password}},
		{`<input name="username"><input name="password" type="password" autocomplete="new-password">` +
			`<input name="password2" type="password">`, "username", []string{"", password, password}},
	} {
		fresh("/register")
		p.x.Eval(t, id, fmt.Sprintf(`function () { document.forms[0].innerHTML = %q }`, tc.form))
		choose("/register")
		p.left(t, id, tc.next, tc.values...)
	}

	// An input below the fold of a page that scrolls inside a box of the window's
	// height is one a person can reach.
	fresh("/login")
	p.x.Eval(t, id, `function () {
		const form = document.forms[0];
		form.insertAdjacentHTML("beforeend", '<div style="height:3000px"></div><input name="below">');
		const shell = document.createElement("div");
		shell.style = "height:100vh;overflow:hidden";
		shell.innerHTML = '<div style="height:100%;overflow:auto"></div>';
		shell.firstChild.append(form);
		document.body.append(shell);
	}`)
	choose("/login")
	p.left(t, id, "below", username, password, "")

	// Inputs that a person cannot see, and a search box, keep no sign-in from
	// being submitted.
	login := p.approved + "/login"
	fresh("/login")
	p.x.Eval(t, id, `function () {
		for (const trap of [
			'<input name="a" style="position:absolute;left:-9999px">',
			'<input name="b" style="position:absolute;left:9999px">',
			'<input name="c" style="position:absolute;clip:rect(0 0 0 0)">',
			'<input name="d" style="clip-path:inset(50%)">',
			'<div style="height:0;overflow:hidden"><input name="e"></div>',
			'<div aria-hidden="true"><input name="f"></div>',
			'<input name="g" tabindex="-1">',
			'<input name="h" style="opacity:0">',
			'<input name="i" style="width:1px;height:1px;padding:0;border:0">',
			'<input name="j" aria-label="Search">',
			'<input name="txtSearch">',
			'<input name="m" style="position:relative;left:9999px">',
			'<input name="k" style="width:0;height:0">',
			'<input name="l" style="clip-path:polygon(0 0,0 0,0 0)">',
		]) document.forms[0].insertAdjacentHTML("beforeend", trap);
	}`)
	p.x.Click(t, login)
	p.choose(t, "plain")
	p.closes(t)
	p.badge(t, "✓")
	p.at(t, id, p.approved+"/totp")
	if len(accepted(p.app, "/login")) != 1 {
		t.Fatalf("posts = %v", p.app.Posts())
	}
}

// unmarkNew takes the marks off a page's new password inputs.
const unmarkNew = `function () {
	for (const el of document.querySelectorAll('[autocomplete="new-password"]')) el.removeAttribute("autocomplete");
}`

// An agent's fill neither fills a new password unasked nor holds back a form
// that asks for more than the account has. Its refusal says how to register.
func TestAgentFillIsNotAPersons(t *testing.T) {
	e := newEnv(t)
	t.Chdir(t.TempDir())
	chrome := chrometest.Start(t)
	server := e.mcp(t, "--user-data-dir", chrome.Dir, "--allow-save", e.approved)
	const plain = "plain"
	server.call(t, "", "save_account", map[string]any{
		"alias": plain, "origins": []string{e.approved}, "username": username, "password": password,
	})
	byCLI := func(t *testing.T, want, id string) outcome {
		return e.cli(t, want, "fill", plain, "--user-data-dir", chrome.Dir, "--target", id)
	}
	byMCP := func(t *testing.T, want, id string) outcome {
		return server.call(t, want, "fill", map[string]any{"alias": plain, "target": id})
	}
	posted := 0
	for name, fill := range map[string]func(*testing.T, string, string) outcome{"cli": byCLI, "mcp": byMCP} {
		t.Run(name, func(t *testing.T) {
			for path, only := range map[string]string{"/register": "username,new-password", "/change": "username,password"} {
				id := chrome.OpenTab(t, e.approved+path)
				got := fill(t, acrederr.NoField, id)
				for _, want := range []string{
					"fill only " + only + ", with submit off",
					`"retry":{"only":["` + strings.ReplaceAll(only, ",", `","`) + `"],"submit":false}`,
				} {
					if !strings.Contains(got.raw, want) {
						t.Errorf("%s: %s lacks %s", path, got.raw, want)
					}
				}
				if values := chrome.Eval(t, id, chrometest.Values); strings.Trim(values, `[]",`) != "" {
					t.Errorf("%s: values = %s", path, values)
				}
			}
			for _, path := range []string{"/combined", "/login/account"} {
				if got := fill(t, "", chrome.OpenTab(t, e.approved+path)); !got.Submitted {
					t.Errorf("%s: %s", path, got.raw)
				}
				posted++
				eventually(t, "the post of "+path, func() bool { return len(e.app.Posts()) == posted })
			}
			// Without marks on the new inputs there is no telling which is which.
			id := chrome.OpenTab(t, e.approved+"/change")
			chrome.Eval(t, id, unmarkNew)
			if got := fill(t, acrederr.AmbiguousField, id); strings.Contains(got.raw, `"retry"`) {
				t.Errorf("unmarked change: %s", got.raw)
			}
			if values := chrome.Eval(t, id, chrometest.Values); strings.Trim(values, `[]",`) != "" {
				t.Errorf("unmarked change: values = %s", values)
			}
		})
	}
}
