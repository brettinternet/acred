package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/brettinternet/acred/internal/fill"
)

func tabsOn(aliases ...string) Browser {
	b := Browser{Name: "Chrome 159"}
	for _, alias := range aliases {
		b.Pages = append(b.Pages, fill.Page{URL: "https://" + alias + ".example"})
	}
	return b
}

// order is the list as it is drawn: its headings, and the names with their marks.
func order(m *model) string {
	var rows []string
	for _, line := range strings.Split(screenText(m), "\n") {
		words := strings.Fields(strings.TrimPrefix(line, "▎"))
		switch {
		case strings.Contains(line, "Open in Chrome"):
			rows = append(rows, "Open:")
		case strings.Contains(line, "Other accounts"):
			rows = append(rows, "Other:")
		case strings.Contains(line, "allow"):
			rows = append(rows, strings.Join(words[:slices.Index(words, "ann")], ""))
		}
	}
	return strings.Join(rows, " ")
}

// f sends a password to the selected account, so a tab that comes or goes may
// not move a row as the person aims at it.
func TestTabsMoveNoRowUntilAsked(t *testing.T) {
	client := &fakeClient{accounts: accounts(t, "a", "b", "c", "d"), browser: tabsOn("b", "d")}
	m := start(t, client)
	expect := func(when, want, selected string) {
		t.Helper()
		if got := order(m); got != want || m.alias != selected || m.visible()[m.cursor].Alias != selected {
			t.Fatalf("%s: %q with %q selected, want %q with %q:\n%s", when, got, m.alias, want, selected, screenText(m))
		}
	}
	poll := func() {
		t.Helper()
		drive(t, m, m.loadTabs())
	}
	expect("at the start", "Open: ●b ●d Other: a c", "b")

	client.browser = tabsOn("a")
	poll()
	expect("after the tabs changed", "Open: b d Other: ●a c", "b")
	client.accounts = accounts(t, "a", "aa", "b", "c", "d")
	drive(t, m, m.loadAccounts())
	expect("after a save", "Open: b d Other: ●a aa c", "b")
	client.tabsErr = errors.New("gone")
	poll()
	expect("while the browser does not answer", "Open: —b —d Other: —a —aa —c", "b")
	client.tabsErr = nil

	press(t, m, "R")
	expect("after R", "Open: ●a Other: aa b c d", "b")
	client.browser = tabsOn("c")
	press(t, m, "f")
	expect("after a fill", "Open: ●c Other: a aa b d", "b")

	client.browser = tabsOn()
	press(t, m, "R")
	expect("with no tab that fits", "a aa b c d", "b")
}

// R asked for the tabs as they are then, and not as a read that already ran saw
// them.
func TestRWaitsForItsOwnReadOfTheTabs(t *testing.T) {
	client := &fakeClient{accounts: accounts(t, "a", "b"), browser: tabsOn("a")}
	m := start(t, client)
	m.loadTabs()
	_, cmd := m.Update(tea.KeyPressMsg{Text: "R", Code: 'R'})
	client.browser = tabsOn("b")
	_, again := m.Update(tabsMsg{browser: tabsOn("a")})
	drive(t, m, cmd)
	drive(t, m, again)
	if got := order(m); got != "Open: ●b Other: a" {
		t.Fatalf("order %q", got)
	}
}

func TestFirstTabsLeaveAListThatWasMovedIn(t *testing.T) {
	for name, tc := range map[string]struct {
		keys           []string
		want, selected string
	}{
		"not moved": {nil, "Open: ●c Other: a b", "c"},
		"moved":     {[]string{"j"}, "a b ●c", "b"},
		"opened":    {[]string{"enter", "esc"}, "Open: ●c Other: a b", "a"},
	} {
		client := &fakeClient{accounts: accounts(t, "a", "b", "c")}
		m := newModel(t.Context(), Options{Client: client, Store: "file"})
		drive(t, m, m.loadAccounts())
		press(t, m, tc.keys...)
		client.browser = tabsOn("c")
		drive(t, m, m.loadTabs())
		if got := order(m); got != tc.want || m.alias != tc.selected {
			t.Errorf("%s: %q with %q selected", name, got, m.alias)
		}
	}
}

func TestPartsAreMovedInAndFiltered(t *testing.T) {
	var names []string
	for i := range 20 {
		names = append(names, fmt.Sprintf("n%02d", i))
	}
	m := start(t, &fakeClient{accounts: accounts(t, names...), browser: tabsOn(names[10:]...)})
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	for _, step := range []struct{ key, selected string }{
		{"[", "n10"}, {"k", "n10"}, {"]", "n00"}, {"]", "n00"}, {"k", "n19"}, {"j", "n00"}, {"j", "n01"},
		{"[", "n00"}, {"[", "n10"}, {"G", "n09"}, {"[", "n00"}, {"ctrl+u", "n18"}, {"ctrl+d", "n00"}, {"g", "n00"}, {"g", "n10"},
	} {
		press(t, m, step.key)
		text := screenText(m)
		if m.alias != step.selected || !strings.Contains(text, "▎") || len(strings.Split(text, "\n")) != 12 {
			t.Fatalf("%s selects %q, want %q:\n%s", step.key, m.alias, step.selected, text)
		}
	}
	// Each account comes into view, and the headings of both parts.
	seen := ""
	for range names {
		seen += order(m) + " "
		press(t, m, "j")
	}
	for _, want := range append([]string{"Open:", "Other:"}, names...) {
		if !strings.Contains(seen, want) {
			t.Errorf("%s never comes into view", want)
		}
	}
	for typed, want := range map[string]string{"9": "Open: ●n19 Other: n09", "n0": "Other: n00", "n1": "Open: ●n10"} {
		press(t, m, append([]string{"/"}, strings.Split(typed, "")...)...)
		press(t, m, "enter", "g", "g")
		if got := order(m); !strings.HasPrefix(got, want) || strings.Count(got, ":") != strings.Count(want, ":") {
			t.Errorf("/%s shows %q", typed, got)
		}
		// The title counts the accounts of both parts, and no heading.
		if count := fmt.Sprintf("[Accounts] %d/20 /%s", len(m.visible()), typed); !strings.Contains(screenText(m), count) {
			t.Errorf("no %q:\n%s", count, screenText(m))
		}
		press(t, m, "esc")
	}
}
