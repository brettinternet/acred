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
	for _, c := range []Change{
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
