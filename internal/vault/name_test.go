package vault

import (
	"strings"
	"testing"
)

func TestNameFromTitle(t *testing.T) {
	long := strings.Repeat("a", 63)
	for title, want := range map[string]string{
		"github":                  "github",
		"My Bank (savings)":       "My-Bank-savings",
		"Café Zürich":             "Cafe-Zurich",
		"ann@example.com":         "ann@example.com",
		"  -- Router -- ":         "Router",
		"Почта":                   "",
		"!!!":                     "",
		long + " b":               long,
		strings.Repeat("x", 4000): strings.Repeat("x", 64),
		"a\x00b\u202ec/d\\e\th":   "a-b-c-d-e-h",
	} {
		got := NameFromTitle(title)
		if got != want {
			t.Errorf("NameFromTitle(%q) = %q, want %q", title, got, want)
		}
		if got != "" && ValidateNewAlias(got) != nil {
			t.Errorf("NameFromTitle(%q) = %q, which is not a name", title, got)
		}
	}
}
