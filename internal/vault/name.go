package vault

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const maxName = 64

// NoCommand is said, in place of a command, of an account under a name that
// ValidateAlias refuses.
const NoCommand = "no acred command reaches it, so remove it with the store's own tools"

// NameRule says what the name of an account or a token can be.
const NameRule = `a name is 1 to 64 ASCII letters, digits, ".", "_", "-", "@", or "+", and starts with a letter or digit`

// ErrName is a name that NameRule refuses. It does not repeat the name, which
// may be a secret put in the wrong place.
var ErrName = errors.New(NameRule)

func letterOrDigit(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func nameRune(c rune) bool { return letterOrDigit(c) || strings.ContainsRune("._-@+", c) }

// ValidateNewAlias is the rule for a name that is given to an account, by add,
// rename, a save from any client, and the file of a backup, or to a token. One
// stored under another name is held to ValidateAlias or ReachableTokenName
// alone, so that it can be used and removed.
func ValidateNewAlias(alias string) error {
	if alias == "" || len(alias) > maxName || !letterOrDigit(rune(alias[0])) ||
		strings.ContainsFunc(alias, func(c rune) bool { return !nameRune(c) }) {
		return ErrName
	}
	return nil
}

// ValidateAlias is what a stored account's name has to be for acred to reach it.
// It rejects one that is empty or holds whitespace, control characters, or path
// separators, so stores may use it as a name or path element.
func ValidateAlias(alias string) error {
	if alias == "" {
		return errors.New("name is empty")
	}
	if !utf8.ValidString(alias) {
		return errors.New("name is not valid UTF-8")
	}
	if alias == "." || alias == ".." {
		return fmt.Errorf("name %q is reserved", alias)
	}
	for _, c := range alias {
		if unicode.IsSpace(c) || unicode.IsControl(c) || c == '/' || c == '\\' {
			return fmt.Errorf("name %q: whitespace, control characters, and path separators are not allowed", alias)
		}
	}
	return nil
}

// ReachableTokenName reports whether acred reaches a stored token, or a
// reference to one, by the name: ValidateAlias, and "." and "..", which were
// token names and are no path, since a token is stored under a longer name.
func ReachableTokenName(name string) bool {
	return name == "." || name == ".." || ValidateAlias(name) == nil
}

// SuggestName is a name made of what s holds that a name may.
func SuggestName(s string) string {
	s = strings.Map(func(c rune) rune {
		if nameRune(c) {
			return c
		}
		return -1
	}, s)
	s = strings.TrimLeftFunc(s, func(c rune) bool { return !letterOrDigit(c) })
	if s == "" {
		return "account"
	}
	return s[:min(len(s), maxName)]
}

// maxTitle bounds what of a title is read for a name, far more than a name holds.
const maxTitle = 1024 // bytes

// NameFromTitle makes a name of the title of a login, such as of another
// manager's, which need not follow NameRule. Accents are dropped, what else a
// name cannot hold becomes "-", and it is "" if no letter or digit is left.
func NameFromTitle(title string) string {
	var b strings.Builder
	gap := false
	for _, c := range norm.NFKD.String(title[:min(len(title), maxTitle)]) {
		switch {
		case unicode.Is(unicode.Mn, c):
		case nameRune(c):
			if gap && b.Len() > 0 && c != '-' {
				b.WriteByte('-')
			}
			gap = false
			b.WriteRune(c)
		default:
			gap = true
		}
	}
	name := strings.TrimLeftFunc(b.String(), func(c rune) bool { return !letterOrDigit(c) })
	return strings.TrimRight(name[:min(len(name), maxName)], "-._@+")
}

// NumberName is name with the number n after it, for another account, cut so that
// the two make a name.
func NumberName(name string, n int) string {
	number := fmt.Sprintf("-%d", n)
	return name[:min(len(name), maxName-len(number))] + number
}

// AccountCommand is command, such as "acred account rm", on the account or token
// name with the options after it, as a shell takes it. A name that starts with a
// hyphen goes after "--", where it is not read as an option.
func AccountCommand(command, name, options string) string {
	if strings.HasPrefix(name, "-") {
		return command + options + " -- " + ShellQuote(name)
	}
	return command + " " + ShellQuote(name) + options
}
