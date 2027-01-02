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
	press(t, m, "2", "enter")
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
	// A site that was not what it lacked is not added: the account is opened as
	// it is, and what no account fixes opens nothing.
	for i, e := range []activity.Entry{
		{Client: "mcp", Operation: "fill", Alias: "github", Origin: "https://third.example", Result: "not_permitted"},
		{Client: "mcp", Operation: "fill", Origin: "https://new.example", Result: "cancelled"},
		{Client: "tui", Operation: "fill", Origin: "https://new.example", Result: "no_matching_account"},
	} {
		account, site := m.fix(e)
		if site != "" || (account != nil) != (i == 0) {
			t.Errorf("%+v opens %v with site %q", e, account, site)
		}
	}
	unread := activity.Entry{Client: "mcp", Operation: "save", Origin: "https://github.example", Result: "not_permitted"}
	if account, site := m.fix(unread); account != nil || site != "" {
		t.Errorf("a listed account's site opens %v with site %q", account, site)
	}
	press(t, m, "2", "/", "o", "t", "h", "e", "r")
	if shown := m.visibleActivity(); len(shown) != 1 || !strings.Contains(shown[0].Origin, "other") {
		t.Fatalf("filtered = %+v", shown)
	}
}
