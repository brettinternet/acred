//go:build browser

// The extension showing and copying stored secrets. The host's clipboard is a
// file under HOME, and never the person's.
package e2e_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/vault"
)

// opens opens the popup on an account's view.
func (p person) opens(t *testing.T, login, name string) string {
	t.Helper()
	p.x.Click(t, login)
	popup := p.x.Popup(t)
	eventually(t, "the account "+name, func() bool {
		return p.x.Eval(t, popup, fmt.Sprintf(`function () {
			const open = document.querySelector('[aria-label="Open %s"]');
			open?.click();
			return !!open || !document.getElementById("account").hidden;
		}`, name)) == "true"
	})
	eventually(t, "its values", func() bool {
		return p.x.Eval(t, popup, `function () { return !!document.querySelector("#values div") }`) == "true"
	})
	return popup
}

// views waits for the popup to show the account of that name, and its values.
func (p person) views(t *testing.T, name string) {
	t.Helper()
	p.is(t, fmt.Sprintf(`document.getElementById("values").checkVisibility() && `+
		`!!document.querySelector("#values div") && document.getElementById("account-name").textContent === %q`, name))
}

// pushes presses the button of a name in the account's view.
func (p person) pushes(t *testing.T, popup, button string) {
	t.Helper()
	eventually(t, "the button "+button, func() bool {
		return p.x.Eval(t, popup, fmt.Sprintf(`function () {
			const button = document.querySelector('[aria-label="%s"]:enabled');
			button?.click();
			return !!button;
		}`, button)) == "true"
	})
}

// holds reports that the popup's document has the value anywhere in it, as text
// or markup.
func (p person) holds(t *testing.T, popup, value string) bool {
	t.Helper()
	return p.x.Eval(t, popup, fmt.Sprintf(`function () {
		return document.body.textContent.includes(%[1]q) || document.body.innerHTML.includes(%[1]q)
	}`, value)) == "true"
}

func (p person) has(t *testing.T, popup, value string) {
	t.Helper()
	eventually(t, "the value in the popup", func() bool { return p.holds(t, popup, value) })
}

func (p person) lacks(t *testing.T, popup, value string) {
	t.Helper()
	eventually(t, "the value to leave the popup", func() bool { return !p.holds(t, popup, value) })
}

func pasted(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "clipboard"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

// TestPersonShowsAndCopies shows and copies a secret, each approved outside the
// browser, and sees a shown one leave the page.
func TestPersonShowsAndCopies(t *testing.T) {
	p := newPerson(t)
	login := p.approved + "/login"
	p.x.OpenTab(t, login)
	popup := p.opens(t, login, alias)
	const field = "4711-4711"
	if p.holds(t, popup, password) || p.holds(t, popup, field) {
		t.Fatal("the view holds a secret")
	}
	asked := func(operation, name string) {
		t.Helper()
		got := question(t)
		if got.Operation != operation || got.Alias != alias || got.Field != name {
			t.Fatalf("asked %+v", got)
		}
		p.shows(t, "Waiting for approval…")
		if p.x.Eval(t, popup, `function () {
			const usable = [...document.querySelectorAll("#account button")]
				.filter((b) => !b.disabled && b.ariaDisabled !== "true")
				.map((b) => b.dataset.does ?? b.id);
			return usable.every((does) => does === "close" || does === "Hide") && usable.includes("close") &&
				document.activeElement !== document.body;
		}`) != "true" {
			t.Fatal("another button can be pressed while the person is asked, or the focus was lost")
		}
	}

	// What the popup says, seen or not, changes nothing of its size.
	height := func() string {
		t.Helper()
		return p.eval(t, `document.body.offsetHeight`)
	}
	before := height()
	still := func(when string) {
		t.Helper()
		if got := height(); got != before {
			t.Fatalf("%s the popup is %spx tall, and was %s", when, got, before)
		}
	}

	// Declined, there is nothing to show.
	p.pushes(t, popup, "Show password")
	asked(confirm.Show, "password")
	answer(t, false)
	p.says(t, "Not approved, so nothing was shown or copied.")
	still("with a failure")
	if p.holds(t, popup, password) {
		t.Fatal("shown without approval")
	}

	show := func() {
		t.Helper()
		p.pushes(t, popup, "Show password")
		asked(confirm.Show, "password")
		answer(t, true)
		p.has(t, popup, password)
	}
	show()
	p.pushes(t, popup, "Hide password")
	p.lacks(t, popup, password)

	// After its time. The clock alone is moved, past the 45 seconds.
	show()
	p.x.EvalMain(t, popup, `(() => { const now = Date.now; Date.now = () => now() + 44000 })()`)
	p.x.EvalMain(t, popup, `new Promise((done) => setTimeout(done, 400))`)
	if !p.holds(t, popup, password) {
		t.Fatal("hidden before its time")
	}
	p.x.EvalMain(t, popup, `(() => { const now = Date.now; Date.now = () => now() + 1000 })()`)
	p.lacks(t, popup, password)

	// When the view is left, by "Back" and by "Edit".
	for _, leave := range []string{"close", "edit"} {
		show()
		p.x.Eval(t, popup, fmt.Sprintf(`function () { document.getElementById(%q).click() }`, leave))
		p.lacks(t, popup, password)
		p.x.ClosePopup(t)
		popup = p.opens(t, login, alias)
	}

	// A copy leaves the value out of the browser.
	p.pushes(t, popup, "Copy badgecode")
	asked(confirm.Copy, "badgecode")
	answer(t, true)
	p.shows(t, "Copied")
	still("after a copy")
	if got := pasted(t); got != field || p.holds(t, popup, field) {
		t.Fatalf("copied %q, or the popup holds it", got)
	}

	// A code shows the seconds it has left, and hides as it ends.
	p.pushes(t, popup, "Show TOTP code")
	asked(confirm.Show, "totp")
	answer(t, true)
	var code string
	eventually(t, "the code", func() bool {
		code = strings.Trim(p.x.Eval(t, popup, `function () {
			const shown = document.querySelector("dd.shown");
			return shown && /^\d+s$/.test(document.querySelector(".left:not(:empty)")?.textContent) ? shown.textContent : ""
		}`), `"`)
		return len(code) == 6
	})
	eventually(t, "the code to end", func() bool {
		return p.x.Eval(t, popup, `function () { return !document.querySelector("dd.shown") }`) == "true"
	})
	p.lacks(t, popup, code)
}

// A popup that closed while the person was asked gets no value: a copy is made
// all the same, and neither is the popup opened again.
func TestRevealOutlivesItsPopup(t *testing.T) {
	p := newPerson(t)
	login := p.approved + "/login"
	p.x.OpenTab(t, login)

	popup := p.opens(t, login, alias)
	p.pushes(t, popup, "Show password")
	question(t)
	p.x.ClosePopup(t)
	answer(t, true)
	p.badge(t, "!")
	if p.x.PopupOpen(t) {
		t.Fatal("the popup opened again")
	}
	if kept := p.keeps(t); strings.Contains(kept, password) {
		t.Fatalf("kept %s", kept)
	}
	p.x.Click(t, login)
	p.says(t, "The popup closed before the value came; show it again.")
	p.badge(t, "")
	if p.holds(t, p.x.Popup(t), password) {
		t.Fatal("the next popup holds the value")
	}
	p.x.ClosePopup(t)

	popup = p.opens(t, login, alias)
	p.pushes(t, popup, "Copy password")
	question(t)
	p.x.ClosePopup(t)
	answer(t, true)
	p.badge(t, "✓")
	if got := pasted(t); got != password {
		t.Fatalf("copied %q", got)
	}
}

// TestPersonUsesAPreviousPassword opens the previous passwords, shows and copies
// one, and puts it back.
func TestPersonUsesAPreviousPassword(t *testing.T) {
	p := newPerson(t)
	const next = "made-up-next-password" // gitleaks:allow (made up)
	p.save(t, vault.Account{Alias: alias, Origins: []string{p.approved}, Username: username, Password: next})
	login := p.approved + "/login"
	p.x.OpenTab(t, login)
	popup := p.opens(t, login, alias)
	if p.x.Eval(t, popup, `function () {
		const closed = document.querySelector("#values details");
		return closed && !closed.open && !document.querySelector("#values details button").checkVisibility()
	}`) != "true" {
		t.Fatal("the previous passwords are not closed under one line")
	}
	p.x.Eval(t, popup, `function () { document.querySelector("#values summary").click() }`)
	// At a large font the buttons go under the date, and neither lie over it nor leave the popup.
	if got := p.x.Eval(t, popup, `function () {
		document.documentElement.style.fontSize = "24px";
		const rows = [...document.querySelectorAll("#values .apart")];
		const over = !rows.length || rows.some((row) => {
			const said = [...row.querySelectorAll("dt > span, dd:first-of-type")].map((e) => e.getBoundingClientRect());
			return [...row.querySelectorAll("button")].some((button) => {
				const b = button.getBoundingClientRect();
				return b.right > innerWidth || said.some((s) => b.left < s.right && s.left < b.right && b.top < s.bottom && s.top < b.bottom);
			});
		});
		document.documentElement.style.fontSize = "";
		return over;
	}`); got != "false" {
		t.Fatalf("a button over a date, or out of the popup: %s", got)
	}
	pushes := func(does, operation string) {
		t.Helper()
		eventually(t, does, func() bool {
			return p.x.Eval(t, popup, fmt.Sprintf(`function () {
				const button = document.querySelector('#values details [aria-label^="%s "]:enabled');
				button?.click();
				return !!button;
			}`, does)) == "true"
		})
		if got := question(t); got.Operation != operation {
			t.Fatalf("asked %+v", got)
		}
		answer(t, true)
	}
	pushes("Show", confirm.Show)
	p.has(t, popup, password)
	pushes("Copy", confirm.Copy)
	eventually(t, "the copy", func() bool { return pasted(t) == password })
	pushes("Use again", confirm.Edit)
	eventually(t, "the account as it is then", func() bool {
		summary, err := p.store.Lookup(t.Context(), alias)
		if err != nil {
			t.Fatal(err)
		}
		account, err := p.store.Reveal(t.Context(), summary)
		return err == nil && account.Password == password && len(account.Previous) == 1 && account.Previous[0].Password == next
	})
	p.shows(t, "Old password restored")
	eventually(t, "the view again, closed", func() bool {
		return p.x.Eval(t, popup, `function () { return document.querySelector("#values details")?.open === false }`) == "true"
	})
}
