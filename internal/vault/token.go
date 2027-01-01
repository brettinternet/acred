package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/brettinternet/acred/internal/acrederr"
)

// A token is what opens another credential manager, such as
// OP_SERVICE_ACCOUNT_TOKEN. It is an item of its own in the store, and an
// account names the tokens its commands get. Its value leaves this package only
// in the environment of such a command.

// tokenPrefix starts a token's name in the store. No account name holds a "/",
// so the two never collide, and no operation on accounts reaches a token.
const tokenPrefix = "token/"

const maxToken = 4096 // bytes

// ValidVariable reports whether name can be the environment variable a command
// gets a token in.
func ValidVariable(name string) bool {
	return name != "" && !unicode.IsDigit(rune(name[0])) && strings.IndexFunc(name, func(c rune) bool {
		return c > unicode.MaxASCII || !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '_'
	}) < 0
}

// CheckToken checks a token's value. Its error never quotes it.
func CheckToken(value string) error {
	if value == "" || len(value) > maxToken || strings.ContainsFunc(value, unicode.IsControl) {
		return fmt.Errorf("a token is 1 to %d bytes, with no control characters", maxToken)
	}
	return nil
}

type tokenMetadata struct {
	// SavedAt orders the items that a Secret Service replacement can leave.
	SavedAt string `json:"saved_at"`
}

type tokenSecret struct {
	Token string `json:"token"`
}

// ErrTokenChanged is a save of a token that is no longer as it was when asked
// about.
var ErrTokenChanged = errors.New("the token changed")

// PutToken creates or replaces a token. asked is what TokenVersion gave when the
// person was asked, and the token is written only if that still holds.
func (s *Service) PutToken(ctx context.Context, name, value string, asked []byte) error {
	if err := ValidateNewAlias(name); err != nil {
		return err
	}
	if err := CheckToken(value); err != nil {
		return err
	}
	meta, err := json.Marshal(tokenMetadata{SavedAt: s.now().Format(time.RFC3339Nano)})
	if err != nil {
		return err
	}
	sec, err := json.Marshal(tokenSecret{Token: value})
	if err != nil {
		return errors.New("encode the token")
	}
	unlock, err := s.Store.Lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	now, err := s.TokenVersion(ctx, name)
	if err != nil {
		return err
	}
	if !bytes.Equal(now, asked) {
		return ErrTokenChanged
	}
	return s.Store.Put(ctx, tokenPrefix+name, meta, sec)
}

// TokenVersion is what changes with each save of a token, or nil without one of
// the name. It does not read the token.
func (s *Service) TokenVersion(ctx context.Context, name string) ([]byte, error) {
	if !ReachableTokenName(name) {
		return nil, nil
	}
	meta, err := s.Store.Metadata(ctx, tokenPrefix+name)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return meta, err
}

// Tokens returns the names of the saved tokens, sorted, without reading any,
// and those of them that cannot be read.
func (s *Service) Tokens(ctx context.Context) ([]string, []Unreadable, error) {
	records, unreadable, err := s.records(ctx, func(alias string) bool { return strings.HasPrefix(alias, tokenPrefix) })
	if err != nil {
		return nil, nil, err
	}
	names := []string{}
	for _, r := range records {
		if name, ok := strings.CutPrefix(r.Alias, tokenPrefix); ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	unreadable = slices.DeleteFunc(unreadable, func(u Unreadable) bool { return !u.Token })
	return names, unreadable, nil
}

// TokenMayBeNamed reports whether an account names the token, saved or not, or
// one cannot be read, so that acred cannot tell. Only an account's secret says
// so, so it reads them.
func (s *Service) TokenMayBeNamed(ctx context.Context, name string) bool {
	account := func(alias string) bool { return !strings.HasPrefix(alias, tokenPrefix) }
	records, unreadable, err := s.records(ctx, account)
	if err != nil || everyAccount(unreadable) != nil {
		return true
	}
	for _, r := range records {
		if !account(r.Alias) {
			continue
		}
		meta, sec, err := s.Store.Get(ctx, r.Alias)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return true
		}
		a, _, err := decodeAccount(r.Alias, meta, sec)
		if err != nil || slices.Contains(slices.Collect(maps.Values(a.Tokens)), name) {
			return true
		}
	}
	return false
}

// DeleteToken removes a token. It returns ErrNotFound without one.
func (s *Service) DeleteToken(ctx context.Context, name string) error {
	if !ReachableTokenName(name) {
		return ErrNotFound
	}
	unlock, err := s.lockToRemove(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return s.Store.Delete(ctx, tokenPrefix+name)
}

// environment reads the tokens that a's commands get, as variables. field is
// that of the command about to run.
func (s *Service) environment(ctx context.Context, a Account, field string) ([]string, error) {
	var env []string
	for _, variable := range slices.Sorted(maps.Keys(a.Tokens)) {
		name := a.Tokens[variable]
		_, sec, err := s.Store.Get(ctx, tokenPrefix+name)
		if errors.Is(err, ErrNotFound) {
			return nil, &acrederr.Error{
				Code: acrederr.SourceFailed,
				Message: fmt.Sprintf("the %s command did not run, since its token is not saved; %s",
					field, s.saveToken(name, variable, false)),
				Details: map[string]any{"field": field, "status": fmt.Sprintf("not run: token %q is not saved", name)},
			}
		}
		if err != nil {
			return nil, err
		}
		var token tokenSecret
		// A decoding error can quote a byte of the token.
		if decodeStrict(sec, &token) != nil || CheckToken(token.Token) != nil {
			return nil, &acrederr.Error{
				Code:    acrederr.StoreDenied,
				Message: "a token of this account cannot be read; " + s.saveToken(name, variable, true),
				Err:     ErrDamaged,
			}
		}
		env = append(env, variable+"="+token.Token)
	}
	return env, nil
}

// saveToken says what gets a command its token again, where the one that an
// account names in variable is not saved or, with saved, cannot be read.
func (s *Service) saveToken(name, variable string, saved bool) string {
	if ValidateNewAlias(name) == nil {
		again := "save it with "
		if saved {
			again = "save it again with "
		}
		return again + AccountCommand("acred token add", name, s.Reach)
	}
	advice := "acred token add takes no such name, since " + NameRule + ": save a token with acred token add <name>" +
		s.Reach + ", then this account again with --token " + variable + "=<name>"
	if saved && ReachableTokenName(name) {
		advice += "; remove the old one with " + AccountCommand("acred token rm", name, s.Reach)
	}
	return advice
}

// RunCommand runs the command of a that prints its username or password, with
// the tokens the account names.
func (s *Service) RunCommand(ctx context.Context, a Account, field string) (string, error) {
	command := a.UsernameCommand
	if field == FieldPassword {
		command = a.PasswordCommand
	}
	env, err := s.environment(ctx, a, field)
	if err != nil {
		return "", err
	}
	return RunCommand(ctx, field, command, env...)
}

// RunTOTPCommand is RunCommand for the TOTP command, which must print a code of
// digits digits.
func (s *Service) RunTOTPCommand(ctx context.Context, a Account, digits int) (string, error) {
	env, err := s.environment(ctx, a, FieldTOTP)
	if err != nil {
		return "", err
	}
	return RunTOTPCommand(ctx, a.TOTPCommand, digits, env...)
}
