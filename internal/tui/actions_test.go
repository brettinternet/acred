package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/brettinternet/acred/internal/fill"
)

// A key that two actions of one place have, or that begins a sequence of another
// there, would never reach the second.
func TestKeysOfAPlaceAreApart(t *testing.T) {
	for at := onList; at <= onQuestion; at <<= 1 {
		var bound []string
		for id, a := range catalog {
			if actionID(id) != doNothing && len(a.bindings()) == 0 {
				t.Errorf("action %d has no key", id)
			}
			if a.on&at == 0 {
				continue
			}
			for _, key := range a.keys {
				for _, other := range bound {
					if key == other || strings.HasPrefix(key, other+" ") || strings.HasPrefix(other, key+" ") {
						t.Errorf("place %b: %q of action %d is hidden by %q", at, key, id, other)
					}
				}
				bound = append(bound, key)
			}
		}
	}
}

// letters are the keys that type text.
func letters(text string) []string { return strings.Split(text, "") }

func listedActions(m *model) []string {
	var names []string
	for _, row := range m.actionRows() {
		if row.where == "" || !row.blocked {
			names = append(names, catalog[row.id].name)
		}
	}
	return names
}

func TestActionsAreFoundAndRun(t *testing.T) {
	client := &fakeClient{
		accounts: accounts(t, "github", "mail"),
		values:   []Value{{Name: "username", Value: "ann"}, {Name: "password", Secret: true}, {Name: "totp", Secret: true}},
		secrets: map[string]Revealed{
			"totp": {Value: "492817", Secret: true, Until: time.Now().Add(20 * time.Second)},
		},
	}
	client.accounts[0].Fields = append(client.accounts[0].Fields, "totp")
	m := start(t, client)
	for typed, want := range map[string][]string{
		"2fa": {"Copy TOTP code", "Show TOTP code"}, "otp copy": {"Copy TOTP code"},
		"login": {"Sign in"}, "delete": {"Remove"}, "gg": {"First"},
	} {
		press(t, m, append([]string{"?"}, letters(typed)...)...)
		if got := listedActions(m); !slices.Equal(got, want) {
			t.Errorf("%q leaves %q", typed, got)
		}
		press(t, m, "ctrl+g")
	}

	// From the accounts it runs in the account, which it opens.
	press(t, m, append(append([]string{":"}, letters("2fa")...), "ctrl+n", "enter")...)
	if text := screenText(m); m.screen != accountScreen || m.actions != nil || !strings.Contains(text, "▎ TOTP code  492 817") {
		t.Fatalf("no code:\n%s", text)
	}
	sentToTerminal = nil
	press(t, m, append(append([]string{"?"}, letters("2fa")...), "enter")...)
	if !slices.Equal(sentToTerminal, []string{"492817"}) {
		t.Fatalf("copied %q:\n%s", sentToTerminal, screenText(m))
	}

	// One that cannot run says why, and enter leaves it there.
	client.values = client.values[:2]
	sentToTerminal = nil
	press(t, m, append(append([]string{"esc", "j", "?"}, letters("2fa")...), "enter")...)
	if text := screenText(m); len(sentToTerminal) != 0 || m.screen != listScreen || m.actions == nil ||
		!strings.Contains(text, "╭ mail ") || !strings.Contains(text, "no TOTP") {
		t.Fatalf("sent %q:\n%s", sentToTerminal, text)
	}
	// Nor does the key of another screen, which is named with it.
	press(t, m, append(append([]string{"ctrl+u"}, letters("put back")...), "enter")...)
	if text := screenText(m); m.actions == nil || !strings.Contains(text, "form ctrl+r") {
		t.Fatalf("a key of the form:\n%s", text)
	}
}

// What is typed must reach no other account than the one the list was opened on.
func TestActionsDoNotRunOnAnotherAccount(t *testing.T) {
	client := &fakeClient{accounts: accounts(t, "github", "mail")}
	m := start(t, client)
	press(t, m, append([]string{"?"}, letters("sign in")...)...)
	client.accounts = client.accounts[1:]
	drive(t, m, m.loadAccounts())
	press(t, m, "enter")
	if text := screenText(m); m.alias != "mail" || len(client.fills) != 0 || !strings.Contains(text, "changed") {
		t.Fatalf("fills %+v:\n%s", client.fills, text)
	}
}

// Nothing in the list leaves a made passphrase, which is then lost.
func TestActionsKeepAMadePassphrase(t *testing.T) {
	made := &heldBackup{}
	m := start(t, &fakeClient{accounts: accounts(t, "github"), backup: made})
	press(t, m, "b", "f", "enter", "enter", "?")
	for range catalog {
		if rows := m.actionRows(); rows[m.actions.cursor].id != doCopyMade {
			press(t, m, "enter")
		}
		press(t, m, "ctrl+n")
	}
	if m.actions == nil || m.backup == nil || m.backup.phase != backupMade || made.passphrase != "" || m.quitting {
		t.Fatalf("left:\n%s", screenText(m))
	}
	press(t, m, "esc", "?", "c", "o", "p", "y", "enter")
	if m.actions != nil || m.copied == nil || m.backup == nil {
		t.Fatalf("not copied:\n%s", screenText(m))
	}
}

func TestSequencesAndTheKeysOfBl(t *testing.T) {
	client := &fakeClient{accounts: accounts(t, "a", "b", "c"), browser: Browser{Pages: []fill.Page{}}}
	m := start(t, client)
	press(t, m, "G", "g")
	if m.alias != "c" {
		t.Fatalf("one g moves to %q", m.alias)
	}
	press(t, m, "g")
	if m.alias != "a" {
		t.Fatalf("g g moves to %q", m.alias)
	}
	// A key that does not go on with the sequence does nothing of its own.
	press(t, m, "g", "d", "g", "esc", "j")
	if m.ask != nil || m.alias != "b" {
		t.Fatalf("selected %q, asked %v", m.alias, m.ask)
	}
	press(t, m, "enter", "ctrl+g")
	if m.screen != listScreen {
		t.Fatalf("ctrl+g stays on screen %d", m.screen)
	}
	press(t, m, "/", "g", "g", "ctrl+g")
	if m.filtering || m.filter.text != "" {
		t.Fatalf("ctrl+g leaves the filter %q", m.filter.text)
	}
	reads := client.reads
	press(t, m, "r")
	if client.reads != reads {
		t.Fatal("r reads the store")
	}
	_, cmd := m.Update(tea.KeyPressMsg{Text: "g", Code: 'g'})
	drive(t, m, cmd)
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if fmt.Sprintf("%T", cmd()) != "tea.QuitMsg" {
		t.Fatal("ctrl+c after g does not quit")
	}
}

// The list hides what was shown, so an action that is found by "hide" must not
// put the secret on the screen again.
func TestHideShowsNoSecret(t *testing.T) {
	const password = "made-up-password" // gitleaks:allow (test fixture)
	m := start(t, &fakeClient{
		accounts: accounts(t, "github"),
		values:   []Value{{Name: "username", Value: "ann"}, {Name: "password", Secret: true}},
		secrets:  map[string]Revealed{"password": {Value: password, Secret: true}},
	})
	press(t, m, "enter", "j", "v")
	if text := screenText(m); !strings.Contains(text, password) {
		t.Fatalf("not shown:\n%s", text)
	}
	press(t, m, append([]string{"?"}, letters("hide")...)...)
	for range m.actionRows() {
		press(t, m, "enter")
		if text := screenText(m); m.shown != nil || strings.Contains(text, password) {
			t.Fatalf("shown again:\n%s", text)
		}
		if m.actions == nil {
			press(t, m, append([]string{"?"}, letters("hide")...)...)
		}
		press(t, m, "ctrl+n")
	}
}

// The status line names esc once, for what it does now.
func TestEscIsNamedOnceForWhatItDoes(t *testing.T) {
	fills := func(m *model) { m.filling = &filling{cancel: func() {}, started: time.Now()} }
	reads := func(m *model) { m.reading, m.cancelRead = true, func() {} }
	copies := func(m *model) { m.copied = &copied{text: "Copied", until: m.now().Add(time.Minute)} }
	for name, tc := range map[string]struct {
		keys []string
		runs []func(*model)
		want string
	}{
		"a fill":                      {nil, []func(*model){fills}, "esc cancel"},
		"a fill in an account":        {[]string{"enter"}, []func(*model){fills}, "esc cancel"},
		"a fill under the list":       {[]string{"?"}, []func(*model){fills}, "esc close"},
		"a fill by a backup":          {[]string{"b"}, []func(*model){fills, copies}, "esc back"},
		"a read":                      {nil, []func(*model){reads}, "esc cancel"},
		"a read in an account":        {[]string{"enter"}, []func(*model){reads}, "esc cancel"},
		"a read in activity":          {[]string{"2"}, []func(*model){reads}, "esc cancel"},
		"a read in status":            {[]string{"3"}, []func(*model){reads}, "esc cancel"},
		"a read under the list":       {[]string{"?"}, []func(*model){reads}, "esc close"},
		"a read under the options":    {[]string{"F"}, []func(*model){reads}, "esc back"},
		"a read and a copy":           {[]string{"enter"}, []func(*model){reads, copies}, "esc cancel"},
		"nothing that runs, and back": {[]string{"enter"}, nil, "esc back"},
	} {
		m := start(t, &fakeClient{accounts: accounts(t, "github"), values: []Value{{Name: "username", Value: "ann"}}})
		press(t, m, tc.keys...)
		for _, run := range tc.runs {
			run(m)
		}
		lines := strings.Split(screenText(m), "\n")
		if line := lines[len(lines)-1]; strings.Count(line, "esc") != 1 || !strings.Contains(line, tc.want) {
			t.Errorf("%s: %q, want %q once", name, line, tc.want)
		}
	}
}
