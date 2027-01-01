package vault

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Causes of a store failure, wrapped by the *acrederr.Error a store returns, so
// that a caller can say what to do about each.
var (
	ErrUnsigned     = errors.New("vault: the build has no keychain entitlement")
	ErrNoKeychain   = errors.New("vault: no keychain is available")
	ErrLocked       = errors.New("vault: the keychain is locked")
	ErrAccessDenied = errors.New("vault: the keychain denied access")

	ErrNoBus        = errors.New("vault: no D-Bus session bus")
	ErrNoProvider   = errors.New("vault: no Secret Service provider")
	ErrNoCollection = errors.New("vault: no default Secret Service collection")
	ErrNotUnlocked  = errors.New("vault: the keyring was not unlocked")
	ErrNoAnswer     = errors.New("vault: the Secret Service did not answer")

	// ErrSaved is a failed save whose item was written and is in use.
	ErrSaved = errors.New("vault: the item was saved")
	// ErrUnsettled is a failed save of which it is not known whether it takes.
	ErrUnsettled = errors.New("vault: whether the item is saved is not known")

	// errOutranked is a failed save whose item was written, while one saved later
	// is in use.
	errOutranked = errors.New("vault: a later item is in use")

	// ErrDamaged is a stored item that cannot be read as it was saved. It can
	// still be deleted.
	ErrDamaged = errors.New("vault: the item is damaged, changed, or sealed with another key")
)

// MayBeWritten reports whether a failed save wrote its item, or may yet, so
// that its caller does not say that nothing was saved.
func MayBeWritten(err error) bool {
	return errors.Is(err, ErrSaved) || errors.Is(err, ErrUnsettled) || errors.Is(err, errOutranked)
}

// notBegun marks the failure of a save or removal that the store did not begin,
// so that nothing was written.
type notBegun struct{ error }

func (e notBegun) Unwrap() error { return e.error }

// Remedy is a store failure that names its own fix. No part of it holds a
// secret or the content of a file.
type Remedy struct {
	Problem, Fix string
	Cause        error
}

func (r *Remedy) Error() string { return r.Problem + "; " + r.Fix }

func (r *Remedy) Unwrap() error { return r.Cause }

// UnreadableError is the refusal to go on without a stored item that cannot be
// read, and so cannot say its setting for agents. Its text names the item or its
// file, which a caller does not repeat to an agent that named none.
type UnreadableError struct{ Err error }

func (e *UnreadableError) Error() string { return e.Err.Error() }

func (e *UnreadableError) Unwrap() error { return e.Err }

// HidesCharacters reports whether text, drawn as it is, would not show all of
// what it holds.
func HidesCharacters(text string) bool {
	return strings.ContainsFunc(text, func(c rune) bool { return !unicode.IsGraphic(c) })
}

// ShellQuote writes s as one word of a POSIX shell command, one that hides
// characters with those as the escapes of $'...'.
func ShellQuote(s string) string {
	if HidesCharacters(s) {
		return escapedWord(s)
	}
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-", r)
	}
	if s != "" && strings.IndexFunc(s, func(r rune) bool { return !plain(r) }) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// escapedWord writes s as a word of $'...', with each byte of a hidden character
// as three octal digits. bash reads that as far back as 3.2, where it does not
// read \u, and no digit that follows is taken for a part of it, as ksh takes
// one that follows \xHH.
func escapedWord(s string) string {
	var b strings.Builder
	b.WriteString("$'")
	for len(s) > 0 {
		c, size := utf8.DecodeRuneInString(s)
		switch {
		case c == '\\' || c == '\'':
			b.WriteByte('\\')
			b.WriteRune(c)
		case unicode.IsGraphic(c):
			b.WriteString(s[:size])
		default:
			for _, part := range []byte(s[:size]) {
				fmt.Fprintf(&b, `\%03o`, part)
			}
		}
		s = s[size:]
	}
	b.WriteString("'")
	return b.String()
}

// StoreInfo names a store and says what it guarantees.
type StoreInfo struct {
	Name string
	// SameUserAccess is whether other processes of the same user can read an item.
	SameUserAccess string
	// AtomicReplace is whether a replacement happens in one step.
	AtomicReplace bool
	// MetadataAtRest is how what listing reads is stored.
	MetadataAtRest string
}
