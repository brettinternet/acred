package confirm

import (
	"strings"
	"testing"
)

// The text is what the person approves: nothing in an alias or a list of
// origins may forge it, reorder it, or push part of it out of view.
func TestTextShowsTheWholeChange(t *testing.T) {
	t.Parallel()
	origins := []string{"https://bank.example", "http://localhost:*"}
	text, err := Change{Operation: Save, Alias: "a\"\u202e\u2800\u3164\nfor", Origins: origins, Replaces: true}.Text()
	want := `replace the account "a\"\u202e\u2800\u3164\nfor" with one for https://bank.example, http://localhost:*`
	if err != nil || text != want {
		t.Fatalf("Text = %q, %v; want %q", text, err, want)
	}
	text, err = Change{Operation: Fill, Alias: "work", Origins: []string{"https://github.com"}}.Text()
	if err != nil || text != `fill the account "work" on https://github.com` {
		t.Fatalf("Text = %q, %v", text, err)
	}
	// The password goes to the frame's site, so the question names it too.
	text, err = Change{
		Operation: SignIn, Alias: "work", Origins: []string{"https://app.example"}, Frame: "https://id.example",
	}.Text()
	want = `let an agent sign in to https://app.example with the account "work", in a frame of https://id.example`
	if err != nil || text != want {
		t.Fatalf("Text = %q, %v; want %q", text, err, want)
	}
	// A further field's name cannot pose as another clause of an edit.
	text, err = Change{
		Operation: Edit, Alias: "work", Origins: []string{"https://github.com"},
		Changed: []string{"username", "account\", and rename it"}, Removed: []string{"totp"},
	}.Text()
	want = `change the username and "account\", and rename it" and remove the TOTP secret of the account "work" ` +
		`for https://github.com`
	if err != nil || text != want {
		t.Fatalf("Text = %q, %v; want %q", text, err, want)
	}
	// A choice of a site says the site and which way, and a field that agents
	// can list from now on is said to be.
	text, err = Change{
		Operation: Edit, Alias: "work", Origins: []string{"https://github.com"},
		Given: []string{"office"}, Exposed: []string{"pin"},
		ToHost: []string{"https://a.example"}, ToWebsite: []string{"https://b.example", "https://c.example"},
	}.Text()
	want = `add "office" to the account "work" of https://github.com, stop keeping "pin" secret in it, ` +
		`so agents can list it, set https://a.example to "Only this host" in it, and set https://b.example, ` +
		`https://c.example to "Whole website" in it`
	if err != nil || text != want {
		t.Fatalf("Text = %q, %v; want %q", text, err, want)
	}
	for _, c := range []Change{
		{Operation: Edit, Alias: "a", Origins: origins, Added: []string{"https://bank.example \u202e"}},
		{Operation: Edit, Alias: "a", Origins: origins, Changed: []string{strings.Repeat("\u00e9", 80)}},
		{Operation: Save, Alias: strings.Repeat("a", 65), Origins: origins},
		{Operation: Save, Alias: "a", Origins: []string{"https://" + strings.Repeat("a.", 250) + "example"}},
		{Operation: Remove, Alias: "a", Origins: strings.Fields(strings.Repeat("https://bank.example ", 30))},
		{Operation: Remove, Alias: "a"},
		{Operation: Save, Alias: "a", Origins: []string{"https://bank.example \u2028https://evil.example"}},
	} {
		if text, err := c.Text(); err == nil {
			t.Errorf("%+v was shown as %q", c, text)
		}
	}
}
