package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/managers"
	"github.com/brettinternet/acred/internal/vault"
)

func (c *fakeClient) Writable(context.Context) error                     { return nil }
func (c *fakeClient) Site(input string, _ bool) (string, error)          { return input, nil }
func (c *fakeClient) Name(context.Context, string) (string, error)       { return "example", nil }
func (c *fakeClient) Remove(context.Context, vault.AccountSummary) error { return nil }
func (c *fakeClient) Save(_ context.Context, form Form, _ Ask) (string, error) {
	c.saves = append(c.saves, form)
	if len(c.refusals) > 0 {
		err := c.refusals[0]
		c.refusals = c.refusals[1:]
		return "", err
	}
	return form.Name, nil
}

// formAccount is a client with one account that holds every kind of secret.
func formAccount(t *testing.T) *fakeClient {
	t.Helper()
	return &fakeClient{accounts: accounts(t, "github"), values: []Value{
		{Name: "username", Value: "ann"}, {Name: "password", Secret: true},
		{Name: "totp", Secret: true}, {Name: "pin", Secret: true},
	}}
}

func paste(t *testing.T, m *model, text string) {
	t.Helper()
	_, cmd := m.Update(tea.PasteMsg{Content: text})
	drive(t, m, cmd)
}

// A typed or pasted secret is never drawn, nor its length, through a save that
// fails and one that succeeds.
func TestFormDrawsNoSecret(t *testing.T) {
	client := formAccount(t)
	client.refusals = []error{&FieldError{Place: PlacePassword, Message: "the store is busy"}}
	m := start(t, client)
	press(t, m, "e", "tab", "tab", "tab", "tab")
	secrets := []string{"qzx-password-one-qzx", "jvq-totp-value-jvq", "wkz-pin-value-wkz", "xqj-new-field-xqj"}
	hidden := func() {
		t.Helper()
		view := screenText(m)
		for _, secret := range secrets {
			// Not a part of it, as a value that scrolls would show.
			if strings.Contains(view, secret[:6]) || strings.Contains(view, secret[len(secret)-6:]) {
				t.Fatalf("a secret is drawn:\n%s", view)
			}
		}
		if strings.Contains(view, "•••••••••") {
			t.Fatalf("a length is drawn:\n%s", view)
		}
	}
	for _, r := range secrets[0] {
		press(t, m, string(r))
		hidden()
	}
	press(t, m, "tab")
	paste(t, m, secrets[1]+"\n")
	hidden()
	press(t, m, "tab")
	paste(t, m, secrets[2])
	hidden()
	press(t, m, "tab", "enter", "c", "tab")
	paste(t, m, secrets[3])
	hidden()
	paste(t, m, "two\nlines")
	if !strings.Contains(screenText(m), "several lines") {
		t.Fatalf("a paste of lines is not refused:\n%s", screenText(m))
	}
	hidden()

	press(t, m, "ctrl+s")
	hidden()
	if m.form == nil || !strings.Contains(screenText(m), "the store is busy") {
		t.Fatalf("the form did not stay:\n%s", screenText(m))
	}
	press(t, m, "ctrl+s")
	hidden()
	if m.form != nil || len(client.saves) != 2 {
		t.Fatalf("not saved: %d", len(client.saves))
	}
	saved := client.saves[1]
	if saved.Password.Text != secrets[0] || saved.TOTP.Text != secrets[1] || len(saved.Fields) != 2 ||
		saved.Fields[0].Value != secrets[2] || saved.Fields[1] != (FieldInput{Name: "c", Value: secrets[3], Secret: true}) {
		t.Errorf("saved %+v", saved)
	}
}

// A cleared secret is removed and ctrl+r keeps it, and what was typed as a secret
// is not drawn as a command or a plain field.
func TestFormClearsAndRestores(t *testing.T) {
	client := formAccount(t)
	m := start(t, client)
	press(t, m, "e", "tab", "tab", "tab", "tab")
	built := func() Input { return m.form.build().Password }
	// Moving keeps it.
	press(t, m, "left", "ctrl+a")
	if built() != (Input{Keep: true}) {
		t.Fatalf("moved: %+v", built())
	}
	press(t, m, "backspace")
	if built() != (Input{}) || !strings.Contains(screenText(m), "removed when saved") {
		t.Fatalf("cleared: %+v\n%s", built(), screenText(m))
	}
	press(t, m, "ctrl+r")
	if built() != (Input{Keep: true}) {
		t.Fatalf("restored: %+v", built())
	}
	press(t, m, "z", "q", "x", "j", "ctrl+t")
	if strings.Contains(screenText(m), "zqxj") || built() != (Input{Keep: true}) ||
		!strings.Contains(screenText(m), "saved value stays") {
		t.Fatalf("switched source: %+v\n%s", built(), screenText(m))
	}
	// A new field that stops being secret.
	press(t, m, "tab", "tab", "tab", "enter", "c", "tab", "z", "q", "x", "j", "ctrl+t")
	if strings.Contains(screenText(m), "zqxj") {
		t.Fatalf("made a field that is not secret:\n%s", screenText(m))
	}
}

// The page that is kept is in the row of its site, which a path does not make new.
func TestFormShowsThePage(t *testing.T) {
	client := formAccount(t)
	client.accounts[0].Page = "https://github.example/login"
	m := start(t, client)
	press(t, m, "e")
	if text := screenText(m); !strings.Contains(text, "https://github.example/login") {
		t.Fatalf("no page:\n%s", text)
	}
	press(t, m, "tab", "2")
	if text := screenText(m); strings.Contains(text, " new") {
		t.Fatalf("another path is a new site:\n%s", text)
	}
	press(t, m, "ctrl+s")
	if len(client.saves) != 1 || client.saves[0].Sites[0].Text != "https://github.example/login2" {
		t.Fatalf("saved %+v", client.saves)
	}
}

// The tokens of an account are said to go only where the save leaves it no
// command.
func TestFormSaysRemovedTokens(t *testing.T) {
	client := formAccount(t)
	client.values[1].Command, client.values[2].Command = true, true
	client.tokens = []string{"op-home", "op-work"}
	m := start(t, client)
	press(t, m, "e")
	row := func(want bool) {
		t.Helper()
		view := screenText(m)
		_, rest, found := strings.Cut(view, "op-home, op-work")
		line, _, _ := strings.Cut(rest, "\n")
		if found != want || want && !strings.Contains(line, "removed when saved") {
			t.Fatalf("tokens row, want %v:\n%s", want, view)
		}
	}
	row(false)
	// A generated password, with the code still from a command.
	press(t, m, "tab", "tab", "tab", "tab", "ctrl+t")
	row(false)
	// The last command cleared.
	press(t, m, "tab", "backspace")
	row(true)
	press(t, m, "ctrl+r")
	row(false)
	// A typed code in its place.
	press(t, m, "ctrl+t", "z")
	row(true)
	// And a new command.
	press(t, m, "ctrl+t", "z")
	row(false)
}

// The account that has the username is offered in place of a second one. Taking
// it keeps what it has, adds what was typed, and draws no typed secret, a field
// it holds unmasked included; no saves a second one, and esc saves nothing.
func TestFormOffersTheExistingAccount(t *testing.T) {
	client := formAccount(t)
	client.values = append(client.values, Value{Name: "company", Value: "initech"})
	offer := &SecondCopy{Account: client.accounts[0]}
	client.refusals = []error{offer, offer, offer}
	m := start(t, client)
	press(t, m, "a")
	paste(t, m, "https://gist.github.example")
	press(t, m, "tab", "tab")
	paste(t, m, "ann")
	press(t, m, "tab")
	paste(t, m, "qzx-password-qzx")
	press(t, m, "tab", "tab", "enter")
	paste(t, m, "company")
	press(t, m, "tab")
	paste(t, m, "jvq-company-jvq")

	press(t, m, "ctrl+s")
	if !strings.Contains(screenText(m), "github has this username on this website. Edit it instead? y/n") {
		t.Fatalf("not offered:\n%s", screenText(m))
	}
	press(t, m, "esc")
	if m.form == nil || m.form.alias != "" || len(client.saves) != 1 {
		t.Fatalf("esc: %d saves\n%s", len(client.saves), screenText(m))
	}

	press(t, m, "ctrl+s", "y")
	if view := screenText(m); strings.Contains(view, "qzx-") || strings.Contains(view, "jvq-") ||
		!strings.Contains(view, "edit github") || !strings.Contains(view, "removed when saved") {
		t.Fatalf("not the edit:\n%s", view)
	}
	keep := Input{Keep: true}
	want := Form{
		Alias: "github", SavedAt: client.accounts[0].SavedAt, Name: "github", Agents: m.form.agents.savedChoice,
		Sites:    []SiteInput{{"https://github.example", "website"}, {"https://gist.github.example", ""}},
		Username: keep, Password: Input{Text: "qzx-password-qzx"}, TOTP: keep,
		Fields: []FieldInput{{Name: "pin", Secret: true, Keep: true}, {Name: "company", Value: "jvq-company-jvq", Secret: true}},
	}
	if got := m.form.build(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	press(t, m, "esc", "y", "a")
	paste(t, m, "https://gist.github.example")
	press(t, m, "ctrl+s", "n")
	if last := client.saves[len(client.saves)-1]; m.form != nil || !last.Anyway || last.Alias != "" {
		t.Fatalf("no second one: %+v\n%s", last, screenText(m))
	}
}

// A question that the window cannot show whole says so, and takes no yes.
func TestQuestionThatDoesNotFit(t *testing.T) {
	for _, size := range [][2]int{{24, 8}, {40, 12}, {80, 24}} {
		for _, answer := range []string{"n", "esc"} {
			m := start(t, formAccount(t))
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			yes := false
			m.ask = &question{
				text: strings.Repeat("long ", size[0]*size[1]/4),
				yes:  func() tea.Cmd { yes = true; return nil },
				n:    func() tea.Cmd { yes = true; return nil },
			}
			if view := screenText(m); !strings.Contains(view, "Window too small · n") {
				t.Errorf("%v:\n%s", size, view)
			}
			press(t, m, "y")
			if m.ask == nil {
				t.Fatalf("%v: y answered", size)
			}
			press(t, m, answer)
			if m.ask != nil || yes {
				t.Errorf("%v: %s: asked %v, yes %v", size, answer, m.ask != nil, yes)
			}
		}
	}
}

// Nothing that happens beside an open form loses it, or ends the program.
func TestFormStays(t *testing.T) {
	client := formAccount(t)
	m := start(t, client)
	press(t, m, "enter", "e")
	// ctrl+t on every row, those with no source included.
	for range 12 {
		press(t, m, "ctrl+t", "tab")
	}
	// A fill that ends with a choice of tabs.
	m.filling = &filling{cancel: func() {}}
	m.Update(fillMsg{err: &acrederr.Error{Code: acrederr.AmbiguousTab, Details: map[string]any{
		"candidates": []fill.Page{{ID: "1", URL: "https://github.example/"}},
	}}})
	if m.screen != formScreen || m.panel != nil {
		t.Fatalf("the form was left: screen %d", m.screen)
	}
	// The account it was opened on is removed elsewhere.
	m.Update(accountsMsg{generation: m.generation})
	press(t, m, "esc")
	if m.ask != nil {
		press(t, m, "y")
	}
	if m.form != nil || m.screen != listScreen {
		t.Fatalf("screen %d", m.screen)
	}
	screenText(m)
}

func (c *fakeClient) Managers() []string { return c.managers }
func (c *fakeClient) Items(context.Context, string) ([]managers.Item, error) {
	return c.items[:1], nil
}

// Pick gives the next of picks, and the next item is then listed.
func (c *fakeClient) Pick(context.Context, managers.Item) (Picked, error) {
	picked := c.picks[0]
	c.picks, c.items = c.picks[1:], c.items[1:]
	return picked, nil
}

// A chosen item takes nothing from what was typed, or was edited after an
// earlier one, where it has nothing to put there.
func TestFormKeepsWhatAnItemDoesNotHave(t *testing.T) {
	client := &fakeClient{
		managers: []string{"Bitwarden"},
		items:    []managers.Item{{}, {Sites: []string{"https://first.example"}}, {}},
		picks: []Picked{
			{},
			{Name: "first", Commands: managers.Commands{Username: "user-1", Password: "pass-1", TOTP: "totp-1"}}, // gitleaks:allow (commands of a test)
			{},
		},
	}
	m := start(t, client)
	press(t, m, "a", "shift+tab", "m", "y")
	// From the name to the password, past its sources to the manager, and choose.
	pick := func() {
		t.Helper()
		m.focusOn(m.form.password, false)
		press(t, m, "ctrl+t", "ctrl+t", "ctrl+t", "enter", "enter")
	}
	pick()
	if built := m.form.build(); built.Name != "my" {
		t.Fatalf("an item with no name: %q\n%s", built.Name, screenText(m))
	}
	pick()
	// The site and the password of the item are edited, the rest is not.
	m.focusOn(m.form.sites[0], false)
	press(t, m, "x")
	m.focusOn(m.form.password, false)
	press(t, m, "x")
	// Round its sources would empty it, so the manager is chosen on the TOTP row.
	m.focusOn(m.form.totp, false)
	press(t, m, "ctrl+t", "enter", "enter")
	built := m.form.build()
	if built.Name != "" || len(built.Sites) != 1 || built.Sites[0].Text != "https://first.examplex" ||
		built.Username != (Input{}) || built.Password != (Input{Text: "pass-1x", Source: Command}) {
		t.Errorf("after a second item: %+v\n%s", built, screenText(m))
	}
}
