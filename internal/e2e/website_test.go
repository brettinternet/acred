//go:build browser

// One account across a website, as a person has it in the popup.
package e2e_test

import (
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	apex = "https://acred.test"
	gist = "https://gist.acred.test"
)

// newWebsite is a person's browser in which the test application answers for the
// hosts of one website over https, on the default port, with no name looked up.
func newWebsite(t *testing.T, granted ...string) person {
	t.Helper()
	e := newEnv(t)
	t.Chdir(t.TempDir())
	server := httptest.NewTLSServer(e.app.Approved())
	t.Cleanup(server.Close)
	address := server.Listener.Addr().String()
	x := chrometest.StartExtensionWith(t, []string{
		"--host-resolver-rules=MAP acred.test:443 " + address + ", MAP *.acred.test:443 " + address,
		"--ignore-certificate-errors",
	}, granted...)
	store, err := vault.Open(chrometest.HostStore())
	if err != nil {
		t.Fatal(err)
	}
	return person{env: e, x: x, store: &vault.Service{Store: store}}
}

func (p person) saved(t *testing.T, name string) vault.AccountSummary {
	t.Helper()
	summary, err := p.store.Lookup(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	return summary
}

// TestPersonFillsAcrossAWebsite signs in on another host than the account's, in
// both directions, without changing the account.
func TestPersonFillsAcrossAWebsite(t *testing.T) {
	for _, hosts := range [][2]string{{apex, gist}, {gist, apex}} {
		t.Run(hosts[1], func(t *testing.T) {
			p := newWebsite(t)
			savedAt, page := hosts[0], hosts[1]
			p.save(t, vault.Account{Alias: "github", Origins: []string{savedAt}, Username: username, Password: password})
			before := p.saved(t, "github")
			login := page + "/login"
			id := p.x.OpenTab(t, login)
			p.x.Click(t, login)
			// The row says which host the account was saved for.
			p.shows(t, "github", username, strings.TrimPrefix(savedAt, "https://"))
			p.focused(t, "github")
			p.press(t, p.x.Popup(t), "Enter")
			p.closes(t)
			p.at(t, id, page+"/totp")
			if len(accepted(p.app, "/login")) != 1 {
				t.Fatalf("posts = %v", p.app.Posts())
			}
			if after := p.saved(t, "github"); !after.SavedAt.Equal(before.SavedAt) || !slices.Equal(after.Origins, before.Origins) {
				t.Fatalf("the account changed: %v", after.Origins)
			}
		})
	}
}

// TestPopupAcrossAWebsite lists the account of the very site first, which the
// shortcut fills, and offers it in place of a second copy.
func TestPopupAcrossAWebsite(t *testing.T) {
	p := newWebsite(t)
	p.save(t, vault.Account{Alias: "apex", Origins: []string{apex}, Username: "other", Password: "not this one"}) // gitleaks:allow
	p.save(t, vault.Account{Alias: "own", Origins: []string{gist}, Username: username, Password: password})
	login := gist + "/login"
	id := p.x.OpenTab(t, login)
	p.x.Click(t, login)
	p.shows(t, "apex", "own", "acred.test")
	p.focused(t, "own")
	popup := p.x.Popup(t)
	rows := p.x.Eval(t, popup, `function () {
		return [...document.querySelectorAll("#accounts li > button:first-child")]
			.map((row) => row.innerText.replace(/\s+/g, " ").trim())
	}`)
	if want := fmt.Sprintf(`["own %s","apex other acred.test"]`, username); rows != want {
		t.Fatalf("rows = %s, want %s", rows, want)
	}
	p.x.ClosePopup(t)
	p.shortcut(t)
	p.at(t, id, gist+"/totp")
	if len(accepted(p.app, "/login")) != 1 {
		t.Fatalf("posts = %v", p.app.Posts())
	}

	// A second account with a username of the website says so, and offers the first.
	p.x.Click(t, gist+"/totp")
	popup = p.x.Popup(t)
	eventually(t, "the form", func() bool {
		return p.x.Eval(t, popup, `function () {
			const add = document.getElementById("add");
			if (add.hidden) return false;
			add.click();
			const { elements } = document.getElementById("save");
			elements.alias.value = "second";
			elements.username.value = "other";
			elements.password.value = "typed anew";
			elements.agents.value = "deny";
			const site = document.querySelector("#sites select");
			site.value = "host";
			document.getElementById("more").click();
			const row = document.getElementById("fields").lastElementChild;
			row.querySelector(".name").value = "pin";
			row.querySelector(".value").value = "2468";
			document.getElementById("submit").click();
			return true;
		}`) == "true"
	})
	p.says(t, "This website already has an account with this username: apex.")
	p.shows(t, "Save anyway", "Update apex")
	p.x.Eval(t, popup, `function () { document.getElementById("other").click() }`)
	// The account's own form, with what was typed, its site, and the tab's, which
	// keeps the choice made for it.
	want := fmt.Sprintf(`["Edit apex","deny","%s","website","%s","host","pin","2468","typed anew"]`, apex, gist)
	var got string
	eventually(t, "the account's form", func() bool {
		got = p.x.Eval(t, popup, `function () {
			const sites = [...document.querySelectorAll("#sites .site")].flatMap((row) =>
				[row.querySelector("input").value, row.querySelector("select").value]);
			const fields = [...document.querySelectorAll("#fields input:not([type=checkbox])")].map((input) => input.value);
			return [document.getElementById("title").textContent, document.querySelector("#save select[name=agents]").value, ...sites, ...fields, document.getElementById("password").value];
		}`)
		return got == want
	})
	if _, err := p.store.Lookup(t.Context(), "second"); err == nil {
		t.Fatal("a second account was saved")
	}
}
