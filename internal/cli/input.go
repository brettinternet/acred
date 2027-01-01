package cli

import (
	"bytes"
	"io"
	"slices"
	"unicode"
	"unicode/utf8"
)

// The line editor drops a control character, such as a tab, and obeys one that
// was pasted, either of which changes a value without a word. typedInput hands
// it unusable instead of each, a control character that it keeps, so that the
// check of what was asked for refuses the answer.
const unusable = "\u0080"

// A terminal in bracketed paste mode sends these around what is pasted.
const pasteStart, pasteEnd = "\x1b[200~", "\x1b[201~"

// editingKeys are the control characters that the line editor edits with, and
// editingSequences the keys it edits with that send more than one: the arrows,
// Home, End, Delete, and Alt with an arrow. Each is handed to it as it knows it,
// which is not how tmux and the Linux console send Home and End.
var (
	editingKeys      = []byte{1, 2, 3, 4, 5, 6, 8, 11, 12, 14, 16, 20, 21, 23, 127}
	editingSequences = map[string]string{
		"\x1b[A": "\x1b[A", "\x1b[B": "\x1b[B", "\x1b[C": "\x1b[C", "\x1b[D": "\x1b[D",
		"\x1b[H": "\x1b[H", "\x1b[1~": "\x1b[H", "\x1bOH": "\x1b[H",
		"\x1b[F": "\x1b[F", "\x1b[4~": "\x1b[F", "\x1bOF": "\x1b[F",
		"\x1b[3~": "\x1b[3~", "\x1b[1;3C": "\x1b[1;3C", "\x1b[1;3D": "\x1b[1;3D",
	}
)

type typedInput struct {
	r       io.Reader
	in, out []byte // read and not yet looked at, looked at and not yet taken
	pasting bool
	err     error // of r
}

func (t *typedInput) Read(p []byte) (int, error) {
	for len(t.out) == 0 {
		for len(t.in) > 0 && t.next() {
		}
		if len(t.out) > 0 {
			break
		}
		if t.err != nil {
			return 0, t.err
		}
		var read [256]byte
		n, err := t.r.Read(read[:])
		t.in, t.err = append(t.in, read[:n]...), err
	}
	n := copy(p, t.out)
	t.out = t.out[n:]
	return n, nil
}

// next looks at what in starts with, or reports false if more must be read
// first.
func (t *typedInput) next() bool {
	pass := func(n int, as string) bool {
		t.out, t.in = append(t.out, as...), t.in[n:]
		return true
	}
	keep := func(n int) bool { return pass(n, string(t.in[:n])) }
	// The editor drops what is typed past 4096 characters, but not what is
	// pasted, so a character is handed to it as pasted.
	character := func(n int, as string) bool {
		if !t.pasting {
			as = pasteStart + as + pasteEnd
		}
		return pass(n, as)
	}
	// partOf reports that b may be the start of marker, cut short by the read.
	partOf := func(b []byte, marker string) bool {
		return t.err == nil && len(b) < len(marker) && string(b) == marker[:len(b)]
	}
	switch c := t.in[0]; {
	case c == '\x1b':
		marker := pasteStart
		if t.pasting {
			marker = pasteEnd
		}
		switch {
		case bytes.HasPrefix(t.in, []byte(marker)):
			t.pasting = !t.pasting
			return keep(len(marker))
		case partOf(t.in, marker):
			return false
		}
		// The editor drops the rest of any other sequence.
		if !t.pasting {
			for key, as := range editingSequences {
				if bytes.HasPrefix(t.in, []byte(key)) {
					return pass(len(key), as)
				}
				if partOf(t.in, key) {
					return false
				}
			}
		}
		return pass(1, unusable)
	case c == '\r' || c == '\n':
		if !t.pasting {
			return keep(1)
		}
		// A line break that ends a paste is Enter. Any other would answer with
		// the first line alone.
		rest := bytes.TrimLeft(t.in, "\r\n")
		n := len(t.in) - len(rest)
		switch {
		case bytes.HasPrefix(rest, []byte(pasteEnd)):
			return pass(n, "\r")
		case partOf(rest, pasteEnd):
			return false
		}
		return pass(n, unusable)
	case c < ' ' || c == 127:
		if !t.pasting && slices.Contains(editingKeys, c) {
			return keep(1)
		}
		return character(1, unusable)
	case c >= utf8.RuneSelf:
		if t.err == nil && !utf8.FullRune(t.in) {
			return false
		}
		// The editor drops what is not UTF-8. A control character beyond ASCII
		// may count as space, as U+0085 does, and be trimmed off an answer.
		r, n := utf8.DecodeRune(t.in)
		if r == utf8.RuneError || unicode.IsControl(r) {
			return character(n, unusable)
		}
		return character(n, string(t.in[:n]))
	}
	return character(1, string(t.in[:1]))
}
