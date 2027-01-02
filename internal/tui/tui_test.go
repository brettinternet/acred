package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/managers"
	"github.com/brettinternet/acred/internal/vault"
)

type fakeClient struct {
	accounts   []vault.AccountSummary
	unreadable []vault.Unreadable
	err        error
	browser    Browser
	tabsErr    error
	checks     []Check
	hang       chan struct{} // the store does not return until this is closed
	reads      int           // of the store, by Accounts and by the checks
	told       error         // why the checks were told the store failed
	fills      []fill.Options
	refusals   []error // of the next fills and saves
	saves      []Form
	values     []Value // of any account
	tokens     []string
	views      int // of any account
	revealed   []string
	secrets    map[string]Revealed
	managers   []string
	items      []managers.Item // listed one at a time, with picks
	picks      []Picked
	log        []activity.Entry
	file       File
	backup     Backup
}

func (c *fakeClient) Activity(context.Context) ([]activity.Entry, error) { return c.log, nil }

func (c *fakeClient) OpenFile(context.Context, string) (File, error) { return c.file, nil }

func (c *fakeClient) NewBackup(context.Context, string) (Backup, error) { return c.backup, nil }
func (c *fakeClient) Asks() bool                                        { return false }

func (c *fakeClient) View(context.Context, string) ([]Value, []string, error) {
	c.views++
	return c.values, c.tokens, nil
}

func (c *fakeClient) UseAgain(context.Context, string, time.Time, time.Time, Ask) error { return nil }

func (c *fakeClient) Reveal(_ context.Context, alias, field string, _ time.Time, _ bool) (Revealed, error) {
	c.revealed = append(c.revealed, alias+" "+field)
	return c.secrets[field], nil
}

func (c *fakeClient) Accounts(context.Context) (vault.Listing, error) {
	c.reads++
	if c.hang != nil {
		<-c.hang
	}
	return vault.Listing{Accounts: c.accounts, Unreadable: c.unreadable}, c.err
}

func (c *fakeClient) Fill(_ context.Context, options fill.Options) (fill.Result, error) {
	c.fills = append(c.fills, options)
	if len(c.refusals) > 0 {
		err := c.refusals[0]
		c.refusals = c.refusals[1:]
		return fill.Result{}, err
	}
	return fill.Result{Filled: []string{"username", "password"}, Submitted: len(options.Only) == 0}, nil
}

func (c *fakeClient) Tabs(context.Context) (Browser, error) { return c.browser, c.tabsErr }
func (c *fakeClient) Checks(_ context.Context, readErr error) []Check {
	// The checks list the store, unless they are told why it just failed.
	if readErr == nil {
		c.reads++
	}
	c.told = readErr
	return c.checks
}

// sentToTerminal is what drive saw the program send to the clipboard.
var sentToTerminal []string

// drive runs cmd and what follows from it, leaving behind any command that does
// not return at once, as a hung call and the next poll do not.
func drive(t *testing.T, m *model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	answer := make(chan tea.Msg, 1)
	go func() { answer <- cmd() }()
	select {
	case msg := <-answer:
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				drive(t, m, c)
			}
			return
		}
		// What would be written to the terminal as OSC 52.
		if fmt.Sprintf("%T", msg) == "tea.setClipboardMsg" {
			sentToTerminal = append(sentToTerminal, fmt.Sprint(msg))
		}
		_, next := m.Update(msg)
		drive(t, m, next)
	case <-time.After(50 * time.Millisecond):
	}
}

func press(t *testing.T, m *model, keys ...string) {
	t.Helper()
	for _, key := range keys {
		msg := tea.KeyPressMsg{Text: key, Code: []rune(key)[0]}
		switch key {
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "left":
			msg = tea.KeyPressMsg{Code: tea.KeyLeft}
		case "backspace":
			msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
		}
		if rest, ok := strings.CutPrefix(key, "ctrl+"); ok {
			msg = tea.KeyPressMsg{Code: []rune(rest)[0], Mod: tea.ModCtrl}
		}
		_, cmd := m.Update(msg)
		drive(t, m, cmd)
	}
}

func screenText(m *model) string { return ansi.Strip(m.View().Content) }

func start(t *testing.T, client *fakeClient) *model {
	t.Helper()
	m := newModel(t.Context(), Options{Client: client, Store: "file"})
	drive(t, m, m.Init())
	return m
}

func accounts(t *testing.T, aliases ...string) []vault.AccountSummary {
	t.Helper()
	service := &vault.Service{Store: &vault.MemoryStore{}}
	for _, alias := range aliases {
		err := service.Save(t.Context(), vault.Account{
			Alias: alias, Origins: []string{"https://" + alias + ".example"}, Username: "ann",
			Password: "not drawn", CreatedVia: vault.CreatedViaCLI, // gitleaks:allow (test fixture)
		}, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	listing, err := service.List(t.Context(), "")
	list := listing.Accounts
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestListCountsTheTabsAnAccountFits(t *testing.T) {
	m := start(t, &fakeClient{
		accounts: accounts(t, "github", "gitlab", "mail"),
		browser: Browser{Name: "Chrome 159", Pages: []fill.Page{
			{URL: "https://github.example/login"}, {URL: "https://github.example/two"},
			{URL: "https://gitlab.example"}, {URL: "https://sub.mail.example"}, {URL: "chrome:"},
		}},
	})
	lines := strings.Split(screenText(m), "\n")
	row := func(alias string) string {
		for _, line := range lines {
			if strings.Contains(line, alias+" ") && strings.Contains(line, "allow") {
				return strings.Join(strings.Fields(line), " ")
			}
		}
		t.Fatalf("no row for %s in\n%s", alias, screenText(m))
		return ""
	}
	for alias, want := range map[string]string{
		"github": "▎●2 github ann https://github.example allow",
		"gitlab": "● gitlab ann https://gitlab.example allow",
		"mail":   "● mail ann https://mail.example allow", // on another host of its website
	} {
		if got := row(alias); got != want {
			t.Errorf("row = %q, want %q", got, want)
		}
	}
}

// What agents may do is in view at 80 columns, whatever else the list holds,
// and finds the accounts.
func TestListSaysWhatAgentsMayDo(t *testing.T) {
	list := accounts(t, "ask", "never", "open")
	list[0].Agents, list[1].Agents = vault.AgentsConfirm, vault.AgentsDeny
	long := strings.Repeat("n", 40)
	list[2].Alias, list[2].Username = long, long
	list[2].Origins = append(list[2].Origins, "https://"+long+".example")
	pages := make([]fill.Page, 100)
	for i := range pages {
		pages[i].URL = list[2].Origins[0]
	}
	m := start(t, &fakeClient{accounts: list, browser: Browser{Name: "Chrome 159", Pages: pages}})
	for _, width := range []int{80, 100, 160} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		for _, want := range []string{"AGENTS", "confirm", "deny", "allow", "●100 "} {
			if text := screenText(m); !strings.Contains(text, want) {
				t.Errorf("no %q at %d columns:\n%s", want, width, text)
			}
		}
	}
	press(t, m, "/", "d", "e", "n", "y", "enter")
	if shown := m.visible(); len(shown) != 1 || shown[0].Alias != "never" {
		t.Errorf("deny leaves %+v", shown)
	}
}

// A list that leaves one out says so, also where it is then empty.
func TestListNamesWhatCannotBeRead(t *testing.T) {
	for _, list := range [][]vault.AccountSummary{accounts(t, "github"), nil} {
		m := start(t, &fakeClient{accounts: list, unreadable: []vault.Unreadable{{Name: "bank"}}})
		text := screenText(m)
		if !strings.Contains(text, "cannot read bank") || strings.Contains(text, "No accounts") {
			t.Errorf("%d read:\n%s", len(list), text)
		}
	}
	long := start(t, &fakeClient{unreadable: []vault.Unreadable{{Name: strings.Repeat("n", 64)}}})
	if text := screenText(long); !strings.Contains(text, "nnn… · 3 says why") {
		t.Errorf("a long name:\n%s", text)
	}
}

func TestDetailNamesTheFields(t *testing.T) {
	list := accounts(t, "github")
	list[0].Username, list[0].UsernameFromCommand = "", true
	list[0].Fields = []string{"username", "password", "totp", "account"}
	m := start(t, &fakeClient{accounts: list})
	text := screenText(m)
	if !strings.Contains(text, "password totp account · saved at the terminal") {
		t.Errorf("no fields in the detail:\n%s", text)
	}
}

func TestStoreThatDoesNotReturn(t *testing.T) {
	client := &fakeClient{hang: make(chan struct{})}
	defer close(client.hang)
	m := start(t, client)
	press(t, m, "j", "?")
	if !strings.Contains(screenText(m), "› ▏") {
		t.Fatalf("no list of actions:\n%s", screenText(m))
	}
	press(t, m, "esc")
	if !strings.Contains(screenText(m), "Reading accounts…") {
		t.Fatalf("no list:\n%s", screenText(m))
	}
	_, cmd := m.Update(tea.KeyPressMsg{Text: "q", Code: 'q'})
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q does not quit")
	}
}

func TestStoreIsReadOnlyAtTheStartAndOnR(t *testing.T) {
	client := &fakeClient{accounts: accounts(t, "github", "mail")}
	m := start(t, client)
	for range 3 {
		_, _ = m.Update(tabsMsg{})
		_, cmd := m.Update(tabsTickMsg{})
		drive(t, m, cmd)
	}
	press(t, m, "j", "3", "?", "esc", "esc", "/", "m", "enter", "esc")
	if client.reads != 2 {
		t.Fatalf("the store was read %d times before R", client.reads)
	}

	// The selection stays on its account as others come and go.
	client.accounts = accounts(t, "aws", "github", "mail")
	press(t, m, "R")
	if client.reads != 4 || m.alias != "mail" || m.cursor != 2 {
		t.Fatalf("reads=%d selected %q at %d", client.reads, m.alias, m.cursor)
	}

	// A later failure leaves the list in view and marks the title.
	client.err = &acrederr.Error{Code: acrederr.StoreDenied, Message: "the keyring is locked"}
	press(t, m, "R")
	text := screenText(m)
	for _, want := range []string{"✗ file", "github", "store_denied · the keyring is locked"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

func TestStatusOpensWhenTheStoreFailsAtTheStart(t *testing.T) {
	client := &fakeClient{
		err: &acrederr.Error{Code: acrederr.StoreDenied, Message: "the keyring is locked"},
		checks: []Check{{
			Name: "store", Status: StatusFail, Code: acrederr.StoreDenied,
			Message: "secret-service (default): the keyring is locked", Fix: "run --unlock --now",
		}},
	}
	m := start(t, client)
	// The store that just refused is not asked again.
	if client.told != client.err {
		t.Fatalf("the checks were told %v", client.told)
	}
	text := screenText(m)
	for _, want := range []string{"[Status] ✗", "✗ store  store_denied", "the keyring is locked", "fix: run --unlock --now"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

// hostile is text that would move the cursor, set the clipboard, reverse the
// order of what follows, or hide what is there.
const hostile = "a\x1b]52;c;aGk=\x07\x1b[2J\u202e\u200bz"

func TestHiddenCharactersAreEscaped(t *testing.T) {
	list := accounts(t, "github")
	a := &list[0]
	a.Alias, a.Username, a.Fields = hostile, hostile, []string{"username", hostile}
	a.Origins = []string{hostile}
	failure := errors.New(hostile)
	m := start(t, &fakeClient{
		accounts: list, tabsErr: failure,
		browser: Browser{Name: hostile},
		checks:  []Check{{Name: "store", Status: StatusFail, Message: hostile, Fix: hostile}},
	})
	m.client.(*fakeClient).values = []Value{{Name: hostile, Value: hostile}}
	m.client.(*fakeClient).secrets = map[string]Revealed{hostile: {Value: hostile, Secret: true}}
	for _, keys := range [][]string{nil, {"enter"}, {"v"}, {"esc", "/", "a", "enter"}, {"3"}} {
		press(t, m, keys...)
		view := m.View().Content
		for _, raw := range []string{"\x1b]", "\x1b[2J", "\x07", "\u202e", "\u200b"} {
			if strings.Contains(view, raw) {
				t.Errorf("%q is drawn as it is after %v", raw, keys)
			}
		}
		if !strings.Contains(view, `\u202e`) {
			t.Errorf("nothing is drawn escaped after %v:\n%s", keys, view)
		}
	}
}

func TestEveryRowFits(t *testing.T) {
	long := strings.Repeat("長い名前", 20)
	list := accounts(t, "github", "mail", "a-very-long-account-name-0123456789")
	list[1].Alias, list[1].Username, list[1].Fields = long, long, []string{"password", long}
	list[1].Origins = []string{"https://" + long, "http://localhost:*"}
	client := &fakeClient{
		accounts: list,
		values:   []Value{{Name: "username", Value: long}, {Name: long, Secret: true, Command: true, Off: true}},
		secrets:  map[string]Revealed{long: {Value: long + long, Secret: true}},
		browser:  Browser{Name: "Chrome 159", Pages: []fill.Page{{URL: "https://github.example"}}},
		checks:   []Check{{Name: "store", Status: StatusFail, Code: acrederr.StoreUnavailable, Message: long, Fix: "run " + long}},
	}
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ASCII} {
		for _, size := range [][2]int{{110, 12}, {80, 24}, {40, 12}, {24, 8}} {
			for name, keys := range map[string][]string{
				"list": nil, "second": {"j"}, "filter": {"/", "a"}, "status": {"3"}, "activity": {"2"}, "filtered": {"/", "a", "enter"},
				"status end": {"3", "G"}, "actions": {"?"}, "actions end": {"?", "ctrl+p", "ctrl+n", "ctrl+n"},
				"actions of an account": {"j", "enter", ":"},
				"account":               {"enter"}, "account shown": {"enter", "j", "v"}, "account copied": {"enter", "j", "y"},
			} {
				for _, failed := range []bool{false, true} {
					client.err, client.tabsErr = nil, nil
					m := newModel(t.Context(), Options{Client: client, Store: "secret-service", SSHHost: "a-long-host-name-of-a-box"})
					m.Update(tea.ColorProfileMsg{Profile: profile})
					m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					drive(t, m, m.Init())
					if failed {
						client.err = &acrederr.Error{Code: acrederr.StoreDenied, Message: long}
						client.tabsErr = &acrederr.Error{Code: acrederr.BrowserUnavailable, Message: long}
						press(t, m, "R")
					}
					press(t, m, keys...)
					rows := strings.Split(m.View().Content, "\n")
					at := fmt.Sprintf("%s at %dx%d, failed=%v, profile %v", name, size[0], size[1], failed, profile)
					if len(rows) != size[1] {
						t.Errorf("%s: %d rows", at, len(rows))
					}
					for _, row := range rows {
						if width := ansi.StringWidth(row); width > size[0] {
							t.Errorf("%s: a row of %d cells: %q", at, width, ansi.Strip(row))
						}
					}
				}
			}
		}
	}
}

// A fill goes to the tab that was chosen, and asks for what was chosen: never
// password with new-password, and no word on submitting unless it was changed.
// The account's passkey is no field to choose.
func TestFillAsksForWhatWasChosen(t *testing.T) {
	tabs := []fill.Page{{ID: "T1", URL: "https://github.example/one"}, {ID: "T2", URL: "https://github.example/two"}}
	client := &fakeClient{
		accounts: accounts(t, "github"),
		browser:  Browser{Name: "Chrome 159", Pages: tabs},
		refusals: []error{&acrederr.Error{
			Code: acrederr.AmbiguousTab, Message: "2 tabs", Details: map[string]any{"candidates": tabs},
		}},
	}
	client.accounts[0].Fields = append(client.accounts[0].Fields, vault.FieldPasskey)
	m := start(t, client)
	press(t, m, "f")
	if text := screenText(m); !strings.Contains(text, "which tab?") || !strings.Contains(text, "github.example/two") {
		t.Fatalf("no menu:\n%s", text)
	}
	press(t, m, "j", "enter")
	if text := screenText(m); !strings.Contains(text, "Filled username, password · submitted") {
		t.Fatalf("no result:\n%s", text)
	}
	// password, then new-password, which drops it.
	press(t, m, "F", "j", " ", "j", " ", "enter")
	press(t, m, "F", " ", "j", "j", "j", " ", "enter")
	// The tab, and submit changed there and back.
	press(t, m, "F", "j", "j", "j", " ", " ", "j", "h", "enter")
	yes := true
	want := []fill.Options{
		{Alias: "github", Open: true},
		{Alias: "github", TargetID: "T2", Open: true},
		{Alias: "github", Only: []string{"new-password"}},
		{Alias: "github", Only: []string{"username"}, Submit: &yes},
		{Alias: "github", TargetID: "T2", Submit: &yes},
	}
	if !reflect.DeepEqual(client.fills, want) {
		t.Fatalf("fills = %+v", client.fills)
	}
	// A failure is drawn with its code.
	client.refusals = []error{&acrederr.Error{Code: acrederr.NoMatchingTab, Message: "no tab"}}
	press(t, m, "f")
	if text := screenText(m); !strings.Contains(text, "no_matching_tab · no tab") {
		t.Fatalf("no failure:\n%s", text)
	}
}

// The person chooses which tab gets the password, so rows of two tabs must not
// read alike where a narrow screen cuts them, wherever the addresses differ.
func TestTabRowsStayApart(t *testing.T) {
	long := strings.Repeat("/settings", 12)
	for name, paths := range map[string][2]string{
		"at the end":    {long + "/profile", long + "/security"},
		"in the middle": {long + "/alice" + long, long + "/carol" + long},
	} {
		tabs := []fill.Page{
			{ID: "T1", URL: "https://github.example" + paths[0]},
			{ID: "T2", URL: "https://github.example" + paths[1]},
		}
		m := start(t, &fakeClient{
			accounts: accounts(t, "github"),
			browser:  Browser{Name: "Chrome 159", Pages: tabs},
			refusals: []error{&acrederr.Error{
				Code: acrederr.AmbiguousTab, Message: "2 tabs", Details: map[string]any{"candidates": tabs},
			}},
		})
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		press(t, m, "f")
		var rows []string
		_, menu, _ := strings.Cut(screenText(m), "which tab?")
		for line := range strings.SplitSeq(menu, "\n") {
			if _, row, found := strings.Cut(line, "https://github"); found {
				rows = append(rows, strings.TrimSpace(row))
			}
		}
		if len(rows) != 2 || rows[0] == rows[1] {
			t.Errorf("%s: rows %q:\n%s", name, rows, screenText(m))
		}
	}
}

// A copied value is never drawn, a shown one is gone when its time is over or
// the account is left, and a secret does not stay on the clipboard.
func TestSecretsDoNotStay(t *testing.T) {
	const password, code = "hunter2-made-up", "492817" // gitleaks:allow (test fixture)
	client := &fakeClient{
		accounts: accounts(t, "github"),
		values:   []Value{{Name: "username", Value: "ann"}, {Name: "password", Secret: true}, {Name: "totp", Secret: true}},
		secrets: map[string]Revealed{
			"username": {Value: "ann"},
			"password": {Value: password, Secret: true},
		},
	}
	m := start(t, client)
	now := time.Now()
	m.now = func() time.Time { return now }
	pass := func(d time.Duration) {
		now = now.Add(d)
		_, cmd := m.Update(secondMsg{})
		drive(t, m, cmd)
	}
	drawn := func(value string) bool {
		text := screenText(m)
		return strings.Contains(text, value) || strings.Contains(text, grouped(value))
	}
	sent := func(want ...string) {
		t.Helper()
		if !reflect.DeepEqual(sentToTerminal, want) {
			t.Fatalf("sent %q, want %q", sentToTerminal, want)
		}
		sentToTerminal = nil
	}
	sentToTerminal = nil

	press(t, m, "enter", "p")
	if drawn(password) || !strings.Contains(screenText(m), "terminal's clipboard · clears in 45s") {
		t.Fatalf("after a copy:\n%s", screenText(m))
	}
	sent(password)
	// A second copy starts the time again.
	pass(30 * time.Second)
	press(t, m, "p")
	pass(30 * time.Second)
	sent(password)
	pass(15 * time.Second)
	sent(" ")
	// A username stays.
	press(t, m, "p", "u")
	pass(time.Minute)
	sent(password, "ann")

	// Shown, then gone: after 45 seconds, when its code ends, and on leaving.
	for _, tc := range []struct {
		field, value string
		stays        time.Duration
	}{{"password", password, 44 * time.Second}, {"totp", code, 19 * time.Second}} {
		m.account.cursor = slices.IndexFunc(client.values, func(v Value) bool { return v.Name == tc.field })
		client.secrets["totp"] = Revealed{Value: code, Secret: true, Until: now.Add(20 * time.Second)}
		press(t, m, "v")
		pass(tc.stays)
		if !drawn(tc.value) {
			t.Fatalf("%s is not shown:\n%s", tc.field, screenText(m))
		}
		pass(time.Second)
		if drawn(tc.value) || m.shown != nil {
			t.Fatalf("%s is still shown:\n%s", tc.field, screenText(m))
		}
	}
	for _, leave := range [][]string{{"?", "esc"}, {"esc", "3", "1", "enter"}, {"esc", "enter"}} {
		m.account.cursor = 1
		press(t, m, "v")
		if !drawn(password) {
			t.Fatalf("not shown:\n%s", screenText(m))
		}
		press(t, m, leave[0])
		if drawn(password) || m.shown != nil {
			t.Fatalf("%s keeps it:\n%s", leave[0], screenText(m))
		}
		press(t, m, leave[1:]...)
		if drawn(password) {
			t.Fatalf("%v brings it back:\n%s", leave, screenText(m))
		}
	}

	// The space of the 45 seconds is Run's to write until it has had time to be
	// written, since a program that quits drops it.
	press(t, m, "p")
	pass(45 * time.Second)
	if !m.clipboard.Clear(0) {
		t.Fatal("a quit would not clear what is being cleared")
	}
	pass(time.Second)
	if m.clipboard.Clear(0) {
		t.Fatal("a quit would clear again")
	}

	// Quitting leaves the clearing to Run, which writes it however many keys come.
	press(t, m, "p")
	q := tea.KeyPressMsg{Text: "q", Code: 'q'}
	_, first := m.Update(q)
	if _, second := m.Update(q); second != nil {
		t.Fatalf("a second q runs %T", second())
	}
	if _, ok := first().(tea.QuitMsg); !ok {
		t.Fatalf("q runs %T", first())
	}
	if !m.clipboard.Clear(0) {
		t.Fatal("nothing is left for Run to clear")
	}
}

func TestRunWritesNoTrace(t *testing.T) {
	trace := filepath.Join(t.TempDir(), "trace.log")
	t.Setenv("TEA_TRACE", trace)
	err := Run(t.Context(), Options{
		Client: &fakeClient{}, Store: "file", Input: strings.NewReader("q"), Output: io.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(trace); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the trace file: %v", err)
	}
}

// An escape sequence that a paste leaves open must not take in the paste's end,
// which would take in every key after it.
func TestCtrlCQuitsAfterAPasteThatLeavesASequenceOpen(t *testing.T) {
	for _, pasted := range []string{"a\x1b]", "a\x1b]0;title", "a\x1bP1$r", "a\x1b_Gx", "a\x1b^x", "a\x1bXx"} {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		input, keys := io.Pipe()
		go func() {
			// The filter, the paste, then ctrl+c, apart as a person sends them.
			for _, typed := range []string{"/", "\x1b[200~" + pasted + "\x1b[201~", "\x03"} {
				_, _ = io.WriteString(keys, typed)
				time.Sleep(100 * time.Millisecond)
			}
		}()
		err := Run(ctx, Options{Client: &fakeClient{}, Store: "file", Input: input, Output: io.Discard})
		if err != nil || ctx.Err() != nil {
			t.Errorf("%q: ctrl+c did not quit: %v", pasted, errors.Join(err, ctx.Err()))
		}
		cancel()
		_ = keys.Close()
	}
}

// The previous passwords are under the password, closed until opened, and one is
// shown as the password is.
func TestPreviousPasswordsAreClosedUntilOpened(t *testing.T) {
	replaced := time.Date(2026, 1, 2, 15, 4, 0, 0, time.Local)
	m := start(t, &fakeClient{
		accounts: accounts(t, "github"),
		values: []Value{
			{Name: "password", Secret: true},
			{Name: "password", Secret: true, Previous: replaced},
		},
		secrets: map[string]Revealed{"password": {Value: "made-up-old", Secret: true}},
	})
	press(t, m, "enter")
	if got := screenText(m); !strings.Contains(got, "Previous") || strings.Contains(got, replacedOn(replaced, time.Now())) {
		t.Fatalf("closed = %s", got)
	}
	press(t, m, "j", "enter", "j", "v")
	if got := screenText(m); !strings.Contains(got, replacedOn(replaced, time.Now())) || !strings.Contains(got, "made-up-old") ||
		strings.Count(got, "made-up-old") != 1 || !strings.Contains(got, "use again") {
		t.Fatalf("opened = %s", got)
	}
	press(t, m, "k", "enter")
	if got := screenText(m); strings.Contains(got, "made-up-old") {
		t.Fatalf("closed again = %s", got)
	}
	// While one is put back nothing else asks, since its question would take
	// the place of that one, and its yes would be given to the wrong question.
	m.account.using = true
	press(t, m, "d")
	if m.ask != nil {
		t.Fatalf("asked %q while putting back", m.ask.text)
	}
}

// enter opens and never sends a password, and f in the open account offers the
// tabs there, with a shown value still whole above them.
func TestEnterOpensAndFSignsInThere(t *testing.T) {
	tabs := []fill.Page{{ID: "T1", URL: "https://github.example/one"}, {ID: "T2", URL: "https://github.example/two"}}
	client := &fakeClient{
		accounts: accounts(t, "github"),
		browser:  Browser{Name: "Chrome 159", Pages: tabs},
		values:   []Value{{Name: "username", Value: "ann"}, {Name: "password", Secret: true}},
		secrets:  map[string]Revealed{"password": {Value: strings.Repeat("made-up ", 60) + "end", Secret: true}},
		refusals: []error{&acrederr.Error{
			Code: acrederr.AmbiguousTab, Message: "2 tabs", Details: map[string]any{"candidates": tabs},
		}},
	}
	m := start(t, client)
	if text := screenText(m); !strings.Contains(text, "f sign in  ? help") {
		t.Fatalf("no keys on the list:\n%s", text)
	}
	press(t, m, "enter")
	if m.screen != accountScreen || len(client.fills) != 0 {
		t.Fatalf("screen %d, fills %+v", m.screen, client.fills)
	}
	press(t, m, "j", "v", "f")
	text := screenText(m)
	if m.screen != accountScreen || !strings.Contains(text, "which tab?") || !strings.Contains(text, "github.example/two") {
		t.Fatalf("no menu in the account:\n%s", text)
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 14})
	if text := screenText(m); strings.Contains(text, "made-up") && !strings.Contains(text, "end") && !strings.Contains(text, "cut off") {
		t.Fatalf("a part of the password passes for all of it:\n%s", text)
	}
	press(t, m, "j", "enter")
	want := []fill.Options{{Alias: "github", Open: true}, {Alias: "github", TargetID: "T2", Open: true}}
	if text := screenText(m); !reflect.DeepEqual(client.fills, want) || m.screen != accountScreen ||
		!strings.Contains(text, "Filled username, password · submitted") {
		t.Fatalf("fills %+v:\n%s", client.fills, text)
	}
	press(t, m, "F")
	if m.panel == nil || !m.panel.form || len(m.panel.fields) == 0 {
		t.Fatalf("no options in the account:\n%s", screenText(m))
	}
}

// The menu of tabs comes when the fill ends. The enter that a person presses on
// another account by then must not fill the one that the menu is of.
func TestLateTabMenuIsNotAnsweredFromAnotherAccount(t *testing.T) {
	tabs := []fill.Page{{ID: "T1", URL: "https://github.example/one"}, {ID: "T2", URL: "https://github.example/two"}}
	for name, tc := range map[string]struct {
		meanwhile []string
		screen    screen
		menu      bool
	}{
		"another open":        {[]string{"j", "enter"}, accountScreen, false},
		"actions of another":  {[]string{"j", "enter", "?"}, accountScreen, false},
		"another selected":    {[]string{"j"}, listScreen, false},
		"the same open":       {[]string{"enter"}, accountScreen, true},
		"actions of the same": {[]string{"enter", "?"}, accountScreen, false}, // what is typed there chooses no tab
		"the same selected":   {nil, listScreen, true},
	} {
		t.Run(name, func(t *testing.T) {
			client := &fakeClient{
				accounts: accounts(t, "github", "gitlab"),
				values:   []Value{{Name: "username", Value: "ann"}},
				refusals: []error{&acrederr.Error{
					Code: acrederr.AmbiguousTab, Message: "2 tabs", Details: map[string]any{"candidates": tabs},
				}},
			}
			m := start(t, client)
			_, ends := m.Update(tea.KeyPressMsg{Text: "f", Code: 'f'})
			press(t, m, tc.meanwhile...)
			drive(t, m, ends)
			text := screenText(m)
			if m.screen != tc.screen || strings.Contains(text, "which tab?") != tc.menu ||
				strings.Contains(text, "ambiguous_tab · 2 tabs") == tc.menu {
				t.Fatalf("screen %d:\n%s", m.screen, text)
			}
			press(t, m, "enter")
			if filled := len(client.fills) == 2; filled != tc.menu {
				t.Fatalf("fills = %+v", client.fills)
			}
		})
	}
}
