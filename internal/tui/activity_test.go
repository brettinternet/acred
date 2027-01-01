package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/activity"
)

// Enter on a refusal must reach the form with the refused site, and no other
// account's, or the person fixes the wrong thing.
func TestEnterOnARefusalOpensWhatFixesIt(t *testing.T) {
	at := time.Now()
	client := formAccount(t)
	client.log = []activity.Entry{
		{Time: at, Client: "mcp", Operation: "fill", Origin: "https://new.example", Result: "no_matching_account"},
		{Time: at, Client: "mcp", Operation: "fill", Alias: "github", Origin: "https://other.example", Result: "origin_not_allowed"},
	}
	m := start(t, client)
	press(t, m, "l", "enter")
	if form := m.form; form == nil || form.alias != "" || form.build().Sites[0].Text != "https://new.example" {
		t.Fatalf("no form for a new account with the site:\n%s", screenText(m))
	}
	press(t, m, "esc")
	if m.screen != activityScreen {
		t.Fatalf("esc did not go back to activity:\n%s", screenText(m))
	}
	press(t, m, "j", "enter")
	if form := m.form; form == nil || form.alias != "github" {
		t.Fatalf("no form of the account:\n%s", screenText(m))
	}
	press(t, m, "ctrl+s")
	if len(client.saves) != 1 || len(client.saves[0].Sites) != 2 || client.saves[0].Sites[1].Text != "https://other.example" {
		t.Fatalf("saves = %+v", client.saves)
	}
	press(t, m, "l", "/", "o", "t", "h", "e", "r")
	if shown := m.visibleActivity(); len(shown) != 1 || !strings.Contains(shown[0].Origin, "other") {
		t.Fatalf("filtered = %+v", shown)
	}
}
