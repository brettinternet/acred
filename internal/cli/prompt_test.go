package cli

import (
	"io"
	"strings"
	"testing"
)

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
