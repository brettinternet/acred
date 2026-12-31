package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

type fakeClient struct {
	accounts []vault.AccountSummary
	err      error
	browser  Browser
	tabsErr  error
	checks   []Check
	hang     chan struct{} // the store does not return until this is closed
	reads    int           // of the store, by Accounts and by the checks
	told     error         // why the checks were told the store failed
	fills    []fill.Options
	refusals []error // of the next fills
}

func (c *fakeClient) Accounts(context.Context) ([]vault.AccountSummary, error) {
	c.reads++
	if c.hang != nil {
		<-c.hang
	}
	return c.accounts, c.err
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
	list, err := service.List(t.Context(), "")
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
			if strings.Contains(line, alias+" ") && strings.Contains(line, "password") {
				return strings.Join(strings.Fields(line), " ")
			}
		}
		t.Fatalf("no row for %s in\n%s", alias, screenText(m))
		return ""
	}
	for alias, want := range map[string]string{
		"github": "▎ github ann https://github.example password ● 2 tabs",
		"gitlab": "gitlab ann https://gitlab.example password ● open",
		"mail":   "mail ann https://mail.example password",
	} {
		if got := row(alias); got != want {
			t.Errorf("row = %q, want %q", got, want)
		}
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
	if !strings.Contains(screenText(m), "keyboard shortcuts") {
		t.Fatalf("no help:\n%s", screenText(m))
	}
	press(t, m, "?")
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
	press(t, m, "j", "s", "?", "esc", "esc", "/", "m", "enter", "esc")
	if client.reads != 2 {
		t.Fatalf("the store was read %d times before r", client.reads)
	}

	// The selection stays on its account as others come and go.
	client.accounts = accounts(t, "aws", "github", "mail")
	press(t, m, "r")
	if client.reads != 4 || m.alias != "mail" || m.cursor != 2 {
		t.Fatalf("reads=%d selected %q at %d", client.reads, m.alias, m.cursor)
	}

	// A later failure leaves the list in view and marks the title.
	client.err = &acrederr.Error{Code: acrederr.StoreDenied, Message: "the keyring is locked"}
	press(t, m, "r")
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
	for _, want := range []string{"status", "✗ store  store_denied", "the keyring is locked", "fix: run --unlock --now"} {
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
	for _, keys := range [][]string{nil, {"/", "a", "enter"}, {"s"}} {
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
		browser:  Browser{Name: "Chrome 159", Pages: []fill.Page{{URL: "https://github.example"}}},
		checks:   []Check{{Name: "store", Status: StatusFail, Code: acrederr.StoreUnavailable, Message: long, Fix: "run " + long}},
	}
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ASCII} {
		for _, size := range [][2]int{{80, 24}, {40, 12}} {
			for name, keys := range map[string][]string{
				"list": nil, "second": {"j"}, "filter": {"/", "a"}, "status": {"s"},
				"status end": {"s", "G"}, "help": {"?"}, "help end": {"?", "G"},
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
						press(t, m, "r")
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
	press(t, m, "enter")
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
		{Alias: "github"},
		{Alias: "github", TargetID: "T2"},
		{Alias: "github", Only: []string{"new-password"}},
		{Alias: "github", Only: []string{"username"}, Submit: &yes},
		{Alias: "github", TargetID: "T2", Submit: &yes},
	}
	if !reflect.DeepEqual(client.fills, want) {
		t.Fatalf("fills = %+v", client.fills)
	}
	// A failure is drawn with its code.
	client.refusals = []error{&acrederr.Error{Code: acrederr.NoMatchingTab, Message: "no tab"}}
	press(t, m, "enter")
	if text := screenText(m); !strings.Contains(text, "no_matching_tab · no tab") {
		t.Fatalf("no failure:\n%s", text)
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
