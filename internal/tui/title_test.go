package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/fill"
)

func titleText(m *model) string {
	row, _ := m.titleRow()
	return ansi.Strip(row)
}

func TestTabsKeepTheirSelectionAndFilter(t *testing.T) {
	entry := func(name string) activity.Entry {
		return activity.Entry{Time: time.Now(), Client: "tui", Operation: "edit", Alias: name, Result: "ok"}
	}
	client := &fakeClient{
		accounts: accounts(t, "github", "gitlab", "mail"),
		log:      []activity.Entry{entry("one"), entry("two"), entry("nine")},
	}
	m := start(t, client)
	press(t, m, "/", "g", "i", "t", "enter", "j", "2", "/", "n", "enter", "j")
	if got := m.selectedName(); m.screen != activityScreen || got != "nine" {
		t.Fatalf("screen %d selects %q", m.screen, got)
	}
	// What comes meanwhile goes above, and the selection stays on its entry.
	client.log = append([]activity.Entry{entry("ten")}, client.log...)
	for _, tc := range []struct{ key, title, selected string }{
		{"1", "[Accounts] 2/3 /git", "gitlab"}, {"3", "[Status]", ""}, {"2", "[Activity] 3/4 /n", "nine"},
		{"g t", "[Status]", ""}, {"g t", "[Accounts] 2/3 /git", "gitlab"},
		{"g T", "[Status]", ""}, {"g T", "[Activity] 3/4 /n", "nine"},
	} {
		press(t, m, strings.Fields(tc.key)...)
		if got := titleText(m); !strings.Contains(got, tc.title) || m.selectedName() != tc.selected {
			t.Fatalf("%s selects %q in %q, want %+v", tc.key, m.selectedName(), got, tc)
		}
	}

	// A number that is typed is text, and leaves nothing that is open.
	press(t, m, "1", "/", "2", "ctrl+g", "a", "1", "2", "3")
	if m.screen != formScreen || m.form.build().Sites[0].Text != "123" {
		t.Fatalf("a number is not typed in the form:\n%s", screenText(m))
	}
	press(t, m, "esc", "y")

	// From an account they go by the tab it was opened from.
	for _, tc := range []struct {
		keys string
		to   screen
	}{{"1", listScreen}, {"2", activityScreen}, {"3", statusScreen}, {"g t", activityScreen}, {"g T", statusScreen}} {
		press(t, m, "1", "enter")
		if got := titleText(m); m.screen != accountScreen || strings.Contains(got, "Accounts") {
			t.Fatalf("no account is open, or tabs are offered: %q", got)
		}
		press(t, m, strings.Fields(tc.keys)...)
		if m.screen != tc.to || m.account != nil {
			t.Fatalf("%s goes from the account to screen %d, want %d", tc.keys, m.screen, tc.to)
		}
	}
}

// The marks are all that says an agent was refused or a check fails.
func TestTabsAreMarkedWithoutColor(t *testing.T) {
	refused := func(ago time.Duration) activity.Entry {
		return activity.Entry{
			Time: time.Now().Add(-ago), Client: "mcp", Operation: "fill", Origin: "https://a.example", Result: "not_permitted",
		}
	}
	client := &fakeClient{
		accounts: accounts(t, "github"),
		log:      []activity.Entry{refused(time.Minute), refused(time.Minute), refused(time.Hour)},
		checks:   []Check{{Name: "store", Status: StatusOK}, {Name: "activity", Status: StatusWarn}},
	}
	m := start(t, client)
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.ASCII})
	expect := func(want string) {
		t.Helper()
		if got := strings.TrimSpace(titleText(m)); !strings.HasPrefix(got, want+"   ") {
			t.Fatalf("title = %q, want %q", got, want)
		}
	}
	expect("acred  [Accounts] 1  Activity ▲ 2  Status ▲")
	client.checks = append(client.checks, Check{Name: "browser", Status: StatusFail})
	press(t, m, "R")
	expect("acred  [Accounts] 1  Activity ▲ 2  Status ✗")
	press(t, m, "2", "1")
	expect("acred  [Accounts] 1  Activity  Status ✗")

	// The same again within the second is another, which a fill reads too.
	client.log = append([]activity.Entry{client.log[0]}, client.log...)
	press(t, m, "f")
	expect("acred  [Accounts] 1  Activity ▲ 1  Status ✗")
	client.log = append([]activity.Entry{{
		Time: time.Now(), Client: "tui", Operation: "fill", Origin: "https://a.example", Result: "ok",
	}}, client.log...)
	press(t, m, "R")
	expect("acred  [Accounts] 1  Activity  Status ✗")
	client.log = append([]activity.Entry{refused(0)}, client.log...)
	press(t, m, "R")
	expect("acred  [Accounts] 1  Activity ▲ 1  Status ✗")
	now := time.Now().Add(11 * time.Minute)
	m.now = func() time.Time { return now }
	expect("acred  [Accounts] 1  Activity  Status ✗")
}

// A fill goes to the store and the browser that the title names, so the tabs
// must not take their room in any window where they fit beside the name of acred.
func TestTabsLeaveTheStoreAndTheBrowserInView(t *testing.T) {
	failure := &acrederr.Error{Code: acrederr.StoreDenied, Message: "locked"}
	for _, host := range []string{"", "box", "a-long-host-name-of-a-box"} {
		for _, failed := range []bool{false, true} {
			client := &fakeClient{
				accounts: accounts(t, "github"), browser: Browser{Name: "Chrome 159", Pages: []fill.Page{}},
				checks: []Check{{Name: "store", Status: StatusFail}},
				log:    []activity.Entry{{Time: time.Now(), Client: "mcp", Operation: "fill", Result: "no_field"}},
			}
			m := newModel(t.Context(), Options{Client: client, Store: "keychain", SSHHost: host})
			drive(t, m, m.Init())
			store, browser := "keychain", "Chrome 159"
			if failed {
				client.err, client.tabsErr = failure, failure
				store, browser = "✗ keychain", "✗ browser"
				press(t, m, "R")
			}
			for _, keys := range [][]string{nil, {"/", "g", "i", "t", "enter"}, {"2"}, {"3"}, {"1", "enter"}} {
				press(t, m, keys...)
				left := ansi.StringWidth(" acred  " + store + "   " + browser)
				right := 0
				if host != "" {
					right = ansi.StringWidth("ssh " + host + " ")
				}
				for width := left; width <= 120; width++ {
					m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
					got := titleText(m)
					all := left+right+2 <= width
					if ansi.StringWidth(got) != width ||
						(all || right == 0 || right+2 > width/2) && (!strings.Contains(got, store) || !strings.Contains(got, browser)) ||
						right > 0 && (all || right+2 <= width/2) && !strings.Contains(got, "ssh "+host) {
						t.Errorf("after %v at %d: %q", keys, width, got)
					}
					if text := screenText(m); m.screen == listScreen && m.filter.text != "" && !strings.Contains(text, "1/1 /git") {
						t.Errorf("no filter at %d:\n%s", width, text)
					}
				}
			}
		}
	}
}
