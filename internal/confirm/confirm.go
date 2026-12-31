// Package confirm asks the person at the computer, outside the browser, whether
// to apply a change that a client in the browser asked for.
package confirm

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// The operations of a Change.
const (
	Save   = "save"
	Remove = "remove"
)

// Change is the whole of what is decided: it holds no value of the account.
type Change struct {
	Operation string   `json:"operation"` // Save or Remove
	Alias     string   `json:"alias"`
	Origins   []string `json:"origins"`
	Replaces  bool     `json:"replaces"` // a save of an alias that has an account
}

// Confirmer asks the person about one change.
type Confirmer interface {
	// Confirm returns nil only if the person approved the change. It withdraws
	// the question and returns an error when ctx ends.
	Confirm(ctx context.Context, change Change) error
}

// ErrUnavailable is a Confirm on a computer with no way to ask.
var ErrUnavailable = errors.New("there is no way to ask for a confirmation")

// ErrTooLong is a change that cannot be shown whole.
var ErrTooLong = errors.New("the confirmation cannot show all of this change")

const (
	// macOS cuts a longer reason, at about 510 characters, without saying so.
	textLimit  = 400
	aliasLimit = 64
)

// Text is the change as a phrase that completes "acred is trying to". It is one
// line of printable ASCII, with everything else in the alias escaped, so that no
// part of it can pose as another, or reorder or hide what follows. A change that
// does not fit is refused rather than cut.
func (c Change) Text() (string, error) {
	// Quotes, and escapes invisible, lookalike, and right-to-left characters.
	alias := strconv.QuoteToASCII(c.Alias)
	if len(alias) > aliasLimit+2 {
		return "", ErrTooLong
	}
	unshowable := func(r rune) bool { return r <= ' ' || r > '~' || r == ',' || r == '"' }
	if len(c.Origins) == 0 {
		return "", errors.New("a change names no origin")
	}
	for _, o := range c.Origins {
		if o == "" || strings.ContainsFunc(o, unshowable) {
			return "", errors.New("an origin cannot be shown")
		}
	}
	origins := strings.Join(c.Origins, ", ")
	var text string
	switch {
	case c.Operation == Remove:
		text = "remove the account " + alias + " of " + origins
	case c.Operation == Save && c.Replaces:
		text = "replace the account " + alias + " with one for " + origins
	case c.Operation == Save:
		text = "save a new account " + alias + " for " + origins
	default:
		return "", errors.New("unknown operation")
	}
	if len(text) > textLimit {
		return "", ErrTooLong
	}
	return text, nil
}
