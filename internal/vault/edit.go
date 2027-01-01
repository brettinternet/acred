package vault

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/totp"
)

// ErrChanged is an edit of an account that is no longer the one it was made of.
var ErrChanged = errors.New("the account changed since it was shown; nothing was changed")

// Edit is a save of a whole account over the one that was shown, which says what
// stays as stored. What is neither given nor kept is removed.
type Edit struct {
	// Account is what was given. Its name may differ, which renames the account.
	// Its passkey and tokens are not read.
	Account Account
	// Keep names the values that stay: username, password, totp, and further
	// fields. The value or command of each must not be given too.
	Keep []string
	// AllowHTTP permits a new http site that is not this machine. A site that the
	// account has stays as it is.
	AllowHTTP bool
}

// Apply returns the account that the edit makes of old. What is given is
// checked as in any save; see validate for what is kept. A passkey stays, and so
// do the tokens while there is a command. Its errors quote no value.
func (e Edit) Apply(old Account) (Account, error) {
	var none Account
	a := e.Account
	a.Values, a.SecretValues = maps.Clone(a.Values), maps.Clone(a.SecretValues)
	for _, name := range e.Keep {
		var had, given bool
		switch name {
		case FieldUsername:
			had, given = old.Username != "" || old.UsernameCommand != "", a.Username != "" || a.UsernameCommand != ""
			a.Username, a.UsernameCommand = old.Username, old.UsernameCommand
		case FieldPassword:
			had, given = old.Password != "" || old.PasswordCommand != "", a.Password != "" || a.PasswordCommand != ""
			a.Password, a.PasswordCommand = old.Password, old.PasswordCommand
		case FieldTOTP:
			had, given = old.TOTP != nil || old.TOTPCommand != "", a.TOTP != nil || a.TOTPCommand != ""
			a.TOTP, a.TOTPCommand = old.TOTP, old.TOTPCommand
		default:
			_, inValues := a.Values[name]
			_, inSecrets := a.SecretValues[name]
			given = inValues || inSecrets
			if value, ok := old.Values[name]; ok {
				had = true
				if a.Values == nil {
					a.Values = map[string]string{}
				}
				a.Values[name] = value
			} else if value, ok := old.SecretValues[name]; ok {
				had = true
				if a.SecretValues == nil {
					a.SecretValues = map[string]string{}
				}
				a.SecretValues[name] = value
			}
		}
		if !had || given {
			return none, errors.New("a value to keep is one the account has, and is not given as well")
		}
	}
	a.Passkey, a.Tokens = old.Passkey, nil
	if a.HasCommand() {
		a.Tokens = old.Tokens
	}
	if a.Agents == "" {
		a.Agents = old.Agents
	}
	for _, site := range a.Origins {
		if slices.Contains(old.Origins, site) {
			continue
		}
		if _, err := origin.ParseAccountOrigin(site, e.AllowHTTP); err != nil {
			return none, err
		}
	}
	a, err := e.validate(a, old)
	if err != nil {
		return none, err
	}
	return a.Inheriting(&AccountSummary{Match: old.Match}), nil
}

// validate is Validate of the account that the edit makes, without asking about
// what stays as old has it: reading permits some of that and saving does not,
// such as a wildcard whose host became a public suffix, and the account goes on
// working. So Validate is given a stand-in for each such thing. It returns a
// with canonical sites.
func (e Edit) validate(a, old Account) (Account, error) {
	const stand = "kept"
	var none Account
	origins, _, err := parseOrigins(a.Origins, true)
	if err != nil {
		return none, err
	}
	// One that is over already may keep or drop sites, and not gain any.
	if len(origins) > MaxSites && len(origins) >= len(old.Origins) && !slices.Equal(origins, old.Origins) {
		return none, errSites
	}
	var match map[string]string
	for site, choice := range a.Match {
		r, err := origin.ParseAccountOrigin(site, true)
		if err != nil || !slices.Contains(origins, r.String()) {
			return none, errors.New("a choice is for a site that the account does not have")
		}
		site = r.String()
		if !slices.Contains(old.Origins, site) || choice != cmp.Or(old.Match[site], MatchWebsite) {
			if err := CheckSiteMatch(site, choice); err != nil {
				return none, err
			}
		}
		if match == nil {
			match = map[string]string{}
		}
		match[site] = choice
	}

	probe := a
	probe.Match, probe.Tokens = nil, nil // the tokens are old's
	probe.Values, probe.SecretValues = maps.Clone(a.Values), maps.Clone(a.SecretValues)
	probe.Origins = slices.DeleteFunc(slices.Clone(origins), func(o string) bool { return slices.Contains(old.Origins, o) })
	if len(probe.Origins) == 0 {
		probe.Origins = []string{"https://kept.invalid"}
	}
	if a.Alias == old.Alias {
		probe.Alias = stand
	}
	for _, name := range e.Keep {
		switch name {
		case FieldUsername:
			if probe.Username != "" {
				probe.Username = stand
			}
		case FieldPassword:
			if probe.Password != "" {
				probe.Password = stand
			}
		case FieldTOTP:
			if probe.TOTP != nil {
				c, err := totp.New([]byte(stand), totp.SHA1, totp.DefaultDigits, totp.DefaultPeriod)
				if err != nil {
					return none, err
				}
				probe.TOTP = &c
			}
		default:
			if _, ok := probe.Values[name]; ok {
				probe.Values[name] = stand
			} else {
				probe.SecretValues[name] = stand
			}
		}
	}
	if _, err := probe.Validate(true); err != nil {
		return none, err
	}
	a.Origins, a.Match = origins, match
	return a, nil
}

// Edit applies the edit to the account that summary describes. It reads the
// account and writes it under one save lock, and fails with ErrChanged if it was
// saved since summary was read, so that nothing saved meanwhile is lost. A
// changed name is a Rename in the same write.
func (s *Service) Edit(ctx context.Context, summary AccountSummary, edit Edit, queue *totp.Queue) (AccountSummary, error) {
	var none AccountSummary
	unlock, err := s.Store.Lock(ctx)
	if err != nil {
		return none, err
	}
	defer unlock()
	now, err := s.Current(ctx, summary.Alias)
	if err != nil {
		return none, err
	}
	if now == nil || !now.SavedAt.Equal(summary.SavedAt) || !slices.Equal(now.Origins, summary.Origins) {
		return none, ErrChanged
	}
	old, err := s.Reveal(ctx, summary)
	if err != nil {
		return none, err
	}
	account, err := edit.Apply(old)
	if err != nil {
		return none, err
	}
	account.SavedAt = s.now()
	if account.Alias != old.Alias {
		return s.move(ctx, summary, account, queue)
	}
	meta, sec, err := account.encode()
	if err != nil {
		return none, err
	}
	if err := s.Store.Put(ctx, account.Alias, meta, sec); err != nil {
		return none, err
	}
	return decodeSummary(account.Alias, meta)
}
