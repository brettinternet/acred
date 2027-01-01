package cli

import (
	"errors"
	"io"
	"strings"
	"testing"

	"golang.org/x/term"

	"github.com/brettinternet/acred/internal/vault"
)

// Nothing typed or pasted is left out of an answer, or edits it, without the
// answer then being refused.
func TestPromptsChangeNoValueSilently(t *testing.T) {
	t.Parallel()

	read := func(input string) string {
		t.Helper()
		lines := newLineEditor(struct {
			io.Reader
			io.Writer
		}{strings.NewReader(input), io.Discard})
		line, err := lines.ReadPassword("")
		if err != nil && !errors.Is(err, term.ErrPasteIndicator) {
			t.Fatalf("read %q: %v", input, err)
		}
		return line
	}
	paste := func(text string) string { return "\x1b[200~" + text + "\x1b[201~" }

	for _, input := range []string{
		"a\tb\r", "a\x00b\r", "a\x1bb\r", "a\xffb\r", "a\ufffdb\r",
		paste("a\tb") + "\r", paste("a\x15b") + "\r", paste("a\x03b") + "\r", paste("a\x7fb") + "\r",
		paste("a\x1b[Db") + "\r", paste("a\rb") + "\r", paste("a\r\nb\r"), "a\x1b[\tbc\r", "a\x1b[31m\r",
		// A control character that is also space, which a trim would take.
		"work\u0085\r", "\u0085y\r", paste("work\u0085") + "\r",
	} {
		if got := read(input); vault.CheckToken(strings.TrimSpace(got)) == nil {
			t.Errorf("%q was taken as %q", input, got)
		}
	}
	long := strings.Repeat("x", 5000)
	for input, want := range map[string]string{
		// The keys that edit a line, and what is pasted whole.
		"xx\x15ac\x1b[Db\r": "abc", "ab\x7fc\r": "ac",
		"bc\x1b[1~a\x1b[4~d\r": "abcd", "bc\x1bOHa\x1bOFd\r": "abcd",
		paste("p@ss wörd") + "\r": "p@ss wörd", paste("token\r"): "token", paste("token\r\n"): "token",
		paste(long) + "\r": long, long + "\r": long,
	} {
		if got := read(input); got != want {
			t.Errorf("%.40q was read as %.40q", input, got)
		}
	}
}

func TestPromptsRecallNoEarlierAnswer(t *testing.T) {
	t.Parallel()

	const up, down = "\x1b[A", "\x1b[B"
	lines := newLineEditor(struct {
		io.Reader
		io.Writer
	}{strings.NewReader("alice\r" + up + "\r" + down + "\r" + up + up + down + "\r"), io.Discard})
	secret := func() (string, error) { return lines.ReadPassword("") }

	if got, err := lines.ReadLine(); got != "alice" || err != nil {
		t.Fatalf("username = %q, %v", got, err)
	}
	// Every later prompt shares the editor, so none may see an earlier answer.
	for _, prompt := range []struct {
		name string
		read func() (string, error)
	}{{"password", secret}, {"TOTP", secret}, {"confirmation", lines.ReadLine}} {
		if got, err := prompt.read(); got != "" || err != nil {
			t.Errorf("%s prompt = %q, %v; want an empty answer", prompt.name, got, err)
		}
	}
}
