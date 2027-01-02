//go:build browser

// What the popup says after an agent was refused.
package e2e_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/vault"
)

// TestPopupSaysThatAnAgentWasRefused refuses an agent, opens what fixes it from
// the popup, and takes the line away with a sign-in.
func TestPopupSaysThatAnAgentWasRefused(t *testing.T) {
	p := newPerson(t, "127.0.0.1")
	// Where the browser's host, in the test's HOME, reads it.
	p.deps.Activity = &activity.Log{Path: filepath.Join(os.Getenv("HOME"), ".local", "state", "acred", "activity.jsonl")}
	agent := p.mcp(t, "--extension", chrometest.Instance)
	unknown, login := p.unapproved+"/login", p.approved+"/login"
	id := p.x.OpenTab(t, unknown)

	agent.call(t, "no_matching_account", "fill", map[string]any{})
	p.x.Click(t, unknown)
	p.shows(t, "Agent refused: no account here", "Add account")
	p.screenshot(t, "popup-add")
	popup := p.x.Popup(t)
	p.x.Eval(t, popup, `function () { document.querySelector("#refused button").click() }`)
	eventually(t, "the form with the page of the site", func() bool {
		return p.x.Eval(t, popup, `function () { return document.querySelector("[name=origins]").value }`) ==
			fmt.Sprintf("%q", unknown)
	})

	// Refused an account that is for another site: Open gives it this one, with
	// the added site marked.
	p.x.ClosePopup(t)
	tabs := agent.call(t, "no_matching_tab", "fill", map[string]any{"alias": alias}).Error.Details.Candidates
	agent.call(t, "origin_not_allowed", "fill", map[string]any{"alias": alias, "target": tabs[0]["id"]})
	p.x.Click(t, unknown)
	p.shows(t, "Agent refused: not for this site", "Open")
	p.screenshot(t, "popup-open")
	popup = p.x.Popup(t)
	p.x.Eval(t, popup, `function () { document.querySelector("#refused button").click() }`)
	eventually(t, "the account's form with the site", func() bool {
		return p.x.Eval(t, popup, `function () {
			const rows = [...document.querySelectorAll("#sites .site")]
			return [document.getElementById("title").textContent, ...rows.map((row) => row.querySelector("input").value),
				rows.at(-1)?.querySelector("select").value, ...rows.map((row) => String(row.querySelector(".new").hidden))]
		}`) == fmt.Sprintf(`["Edit %s",%q,%q,"website","true","false"]`, alias, p.approved, p.unapproved)
	})
	p.screenshot(t, "popup-edit")
	// Nothing was saved by opening it.
	if got := p.cli(t, "", "account", "list").raw; strings.Contains(got, p.unapproved) {
		t.Fatalf("the site was saved: %s", got)
	}

	// A refusal on a site goes once a sign-in there succeeds.
	p.x.ClosePopup(t)
	p.goTo(t, id, login)
	agent.call(t, "no_field", "fill", map[string]any{"alias": alias, "only": []string{"totp"}})
	p.x.Click(t, login)
	p.shows(t, "Agent refused: no field to fill", "Open")
	p.press(t, p.x.Popup(t), "Enter")
	p.closes(t)
	p.at(t, id, p.approved+"/home")
	p.goTo(t, id, login)
	p.x.Click(t, login)
	p.shows(t, alias)
	if got := p.x.Eval(t, p.x.Popup(t), `function () { return document.getElementById("refused").hidden }`); got != "true" {
		t.Fatalf("the refusal stayed after a sign-in: %s", got)
	}
}

// screenshot writes the popup in light and dark to $ACRED_SHOTS, if set.
func (p person) screenshot(t *testing.T, name string) {
	t.Helper()
	dir := os.Getenv("ACRED_SHOTS")
	if dir == "" {
		return
	}
	call := p.devtools(t, p.x.Popup(t))
	for _, scheme := range []string{"light", "dark"} {
		call("Emulation.setEmulatedMedia", map[string]any{
			"features": []map[string]string{{"name": "prefers-color-scheme", "value": scheme}},
		})
		png, err := base64.StdEncoding.DecodeString(call("Page.captureScreenshot", map[string]any{}))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+"-"+scheme+".png"), png, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// devtools is a DevTools session of the page, which returns the data of each reply.
func (p person) devtools(t *testing.T, page string) func(method string, params map[string]any) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	// The emulation holds while its session does, so one takes both.
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(p.x.HTTP, "http")+"/devtools/page/"+page, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	conn.SetReadLimit(16 << 20)
	return func(method string, params map[string]any) (data string) {
		var reply struct{ Result struct{ Data string } }
		if err := wsjson.Write(ctx, conn, map[string]any{"id": 1, "method": method, "params": params}); err != nil {
			t.Fatal(err)
		}
		if err := wsjson.Read(ctx, conn, &reply); err != nil {
			t.Fatal(err)
		}
		return reply.Result.Data
	}
}

// TestPopupAddsAHostOfTheSameWebsite: the account is listed on another host of
// its website, and an agent that was refused there still needs the host added.
func TestPopupAddsAHostOfTheSameWebsite(t *testing.T) {
	p := newWebsite(t, apex, gist)
	p.deps.Activity = &activity.Log{Path: filepath.Join(os.Getenv("HOME"), ".local", "state", "acred", "activity.jsonl")}
	account := vault.Account{Alias: "github", Origins: []string{apex}, Username: username, Password: password}
	p.save(t, account)
	// The agent reads the store of this process, the popup that of its host.
	account.CreatedVia = vault.CreatedViaCLI
	store, err := p.deps.OpenStore(vault.Options{})
	if err == nil {
		err = (&vault.Service{Store: store}).Save(t.Context(), account, false)
	}
	if err != nil {
		t.Fatal(err)
	}
	login := gist + "/login"
	p.x.OpenTab(t, login)
	agent := p.mcp(t, "--extension", chrometest.Instance)
	agent.call(t, "origin_not_allowed", "fill", map[string]any{"alias": "github"})
	p.x.Click(t, login)
	p.shows(t, "Agent refused: not for this site", "Open", "github")
	popup := p.x.Popup(t)
	p.x.Eval(t, popup, `function () { document.querySelector("#refused button").click() }`)
	eventually(t, "the account's form with the host", func() bool {
		return p.x.Eval(t, popup, `function () {
			return [...document.querySelectorAll("#sites .site")].map((row) =>
				[row.querySelector("input").value, row.querySelector(".new").hidden].join(" "))
		}`) == fmt.Sprintf(`["%s true","%s false"]`, apex, gist)
	})
}
