package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/fill"
)

const paneSecret = "made-up-shown" // gitleaks:allow (test fixture)

func startWide(t *testing.T, client *fakeClient) *model {
	t.Helper()
	m := start(t, client)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	return m
}

func paneClient(t *testing.T) *fakeClient {
	return &fakeClient{
		accounts: accounts(t, "aws", "github", "mail"),
		values:   []Value{{Name: "username", Value: "ann"}, {Name: "password", Secret: true}},
		secrets:  map[string]Revealed{"username": {Value: "ann"}, "password": {Value: paneSecret, Secret: true}},
	}
}

// paneText is what is drawn at the right of the list.
func paneText(t *testing.T, m *model) string {
	t.Helper()
	var rows []string
	for line := range strings.SplitSeq(screenText(m), "\n") {
		if _, pane, ok := strings.Cut(line, "│"); ok {
			rows = append(rows, strings.Join(strings.Fields(pane), " "))
		}
	}
	if len(rows) == 0 {
		t.Fatalf("no pane:\n%s", screenText(m))
	}
	return strings.Join(rows, "\n")
}

// A read of the whole secret for each row that is passed would ask a locked
// keyring again and again.
func TestPaneFollowsTheCursorWithoutTheStore(t *testing.T) {
	client := paneClient(t)
	client.browser = Browser{Name: "Chrome 159", Pages: []fill.Page{{URL: "https://github.example/login"}}}
	at := time.Now()
	for i, name := range []string{"first", "second", "third", "fourth"} {
		client.log = append(client.log,
			activity.Entry{Time: at, Client: "mcp", ClientName: name, Operation: "fill", Alias: "github", Result: "ok"},
			activity.Entry{Time: at, Client: "mcp", ClientName: fmt.Sprint("other", i), Operation: "fill", Alias: "mail", Result: "ok"})
	}
	m := startWide(t, client)
	reads := client.reads
	pane := paneText(t, m)
	for _, want := range []string{"github\n", "Username ann u", "Password •••••••• p", "Agents allow", "Open tab github.example/login f", "Recent", "first fill ok", "third fill ok"} {
		if !strings.Contains(pane, want) {
			t.Errorf("no %q in\n%s", want, screenText(m))
		}
	}
	if strings.Contains(pane, "fourth") || strings.Contains(pane, "other") || strings.Contains(pane, "▎") {
		t.Errorf("another use, or the keys, are in the pane:\n%s", screenText(m))
	}
	for _, step := range []struct{ key, alias string }{{"j", "aws"}, {"j", "mail"}, {"[", "aws"}, {"[", "github"}, {"G", "mail"}} {
		press(t, m, step.key)
		if pane := paneText(t, m); !strings.HasPrefix(pane, step.alias+"\n") {
			t.Errorf("%s shows\n%s", step.key, pane)
		}
	}
	if client.views != 0 || client.reads != reads || len(client.revealed) != 0 {
		t.Fatalf("%d views, %d reads, revealed %q", client.views, client.reads-reads, client.revealed)
	}
	press(t, m, "l")
	if client.views != 1 || !strings.Contains(paneText(t, m), "▎") {
		t.Fatalf("%d views:\n%s", client.views, screenText(m))
	}
}

// The password that is pasted must be of the account that was selected as the
// key was pressed, or none.
func TestCopyFromTheListIsOfTheSelectedAccount(t *testing.T) {
	for _, width := range []int{80, 120} {
		client := paneClient(t)
		m := start(t, client)
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		press(t, m, "j")
		p := tea.KeyPressMsg{Text: "p", Code: 'p'}

		sentToTerminal = nil
		_, copies := m.Update(p)
		client.accounts = accounts(t, "aaa", "aws", "github", "mail")
		drive(t, m, m.loadAccounts())
		drive(t, m, copies)
		if !slices.Equal(client.revealed, []string{"github password"}) || !slices.Equal(sentToTerminal, []string{paneSecret}) ||
			m.screen != listScreen || client.views != 0 || strings.Contains(screenText(m), paneSecret) {
			t.Fatalf("at %d: revealed %q, sent %q:\n%s", width, client.revealed, sentToTerminal, screenText(m))
		}

		for _, leave := range []string{"j", "?", "e", "2"} {
			sentToTerminal = nil
			_, copies = m.Update(p)
			press(t, m, leave)
			drive(t, m, copies)
			if len(sentToTerminal) != 0 || m.revealing != nil {
				t.Fatalf("at %d: %s leaves the copy, sent %q", width, leave, sentToTerminal)
			}
			press(t, m, "esc")
			press(t, m, "1")
		}
	}
}

// A shown value goes, and one that is waited for does not come, once the keys or
// the cursor are elsewhere.
func TestLeavingTheAccountHidesItsValue(t *testing.T) {
	for _, width := range []int{80, 120} {
		for key, now := range map[string]string{"J": "mail", "K": "aws", "h": "github", "left": "github", "esc": "github", "backspace": "github", "tab": "github", "/": "github", "2": "github"} {
			m := start(t, paneClient(t))
			m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
			press(t, m, "j", "enter", "j", "v")
			if text := screenText(m); !strings.Contains(text, paneSecret) {
				t.Fatalf("not shown:\n%s", text)
			}
			press(t, m, key)
			if text := screenText(m); strings.Contains(text, paneSecret) || m.shown != nil || m.alias != now {
				t.Fatalf("%s at %d keeps it, with %s selected:\n%s", key, width, m.alias, text)
			}
			if (m.screen == accountScreen) != (key == "J" || key == "K") {
				t.Fatalf("%s goes to screen %d", key, m.screen)
			}
			for _, asked := range []rune{'v', 'p'} {
				m := start(t, paneClient(t))
				m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
				press(t, m, "j", "enter", "j")
				sentToTerminal = nil
				_, comes := m.Update(tea.KeyPressMsg{Text: string(asked), Code: asked})
				press(t, m, key)
				if key == "esc" {
					// The first one cancels, and the next goes back.
					press(t, m, key)
				}
				drive(t, m, comes)
				if text := screenText(m); strings.Contains(text, paneSecret) || len(sentToTerminal) != 0 || m.alias != now {
					t.Fatalf("%s at %d does not cancel %c, sent %q:\n%s", key, width, asked, sentToTerminal, text)
				}
			}
		}
	}
}

func TestResizingKeepsTheOpenAccount(t *testing.T) {
	client := paneClient(t)
	m := startWide(t, client)
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.ASCII})
	press(t, m, "j", "enter", "j", "v")
	for _, width := range []int{120, 109, 110, 60, 200} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		text := screenText(m)
		if !strings.Contains(text, "▎ Password") || !strings.Contains(text, paneSecret) || strings.Count(text, "▎") != 1 ||
			strings.Contains(text, "NAME") != (width >= 110) || client.views != 1 {
			t.Errorf("at %d, after %d views:\n%s", width, client.views, text)
		}
	}
}

// The row beside the pane is of the account in it, whatever the list kept.
func TestAccountOfAnEntryIsSelectedBesideThePane(t *testing.T) {
	client := paneClient(t)
	client.log = []activity.Entry{{Time: time.Now(), Client: "mcp", Operation: "fill", Alias: "mail", Result: "not_permitted"}}
	m := startWide(t, client)
	press(t, m, "/", "a", "w", "s", "enter", "2", "enter")
	if text := screenText(m); m.screen != accountScreen || !strings.Contains(text, "› ") || m.visible()[m.cursor].Alias != "mail" ||
		!strings.HasPrefix(paneText(t, m), "mail\n") {
		t.Fatalf("selected %s:\n%s", m.alias, text)
	}
	// "/" filters the accounts, and not the activity it was opened from.
	press(t, m, "/")
	if m.screen != listScreen || !m.filtering {
		t.Fatalf("/ goes to screen %d", m.screen)
	}
	press(t, m, "enter")
	if shown := m.visible(); len(shown) != 1 || shown[m.cursor].Alias != "aws" || m.alias != "aws" {
		t.Fatalf("the filter leaves %+v with %s", shown, m.alias)
	}
}
