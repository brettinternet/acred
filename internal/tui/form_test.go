package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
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

// Nothing that happens beside an open form loses it, or ends the program.
func TestFormStays(t *testing.T) {
	client := formAccount(t)
	m := start(t, client)
	press(t, m, "o", "e")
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
