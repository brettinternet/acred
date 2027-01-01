package vault

// Accounts of another manager's export, beside those of the store. Unlike a
// backup's they are not trusted to be whole: nothing of an account here is
// replaced but its password and TOTP secret.

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
)

// Imported is a login of an export beside what the store has of it. It never
// prints its values.
type Imported struct {
	// Account is the one of the file. One that is new has the name it is to be
	// added under.
	Account Account
	// Here is the account that has the login already, or nil if it is new.
	Here *AccountSummary
	// Differs names the values of the file that the account here does not have:
	// FieldPassword and FieldTOTP.
	Differs []string
	// Twice says that an earlier login of the file is this one, which has its
	// sites.
	Twice bool
}

// maxMergedSites bounds the sites that one login twice in a file can gather.
const maxMergedSites = 100

// sharesSite reports whether one of the sites is one of the account's.
func (s AccountSummary) sharesSite(sites []string) bool {
	return slices.ContainsFunc(sites, func(site string) bool { return slices.Contains(s.Origins, site) || s.Matches(site) })
}

// sameValues reports whether two logins of a file are one.
func sameValues(a, b Account) bool {
	return a.Password == b.Password && sameTOTP(a, b) && maps.Equal(a.SecretValues, b.SecretValues)
}

func sameTOTP(a, b Account) bool {
	x, y := a.TOTP, b.TOTP
	if x == nil || y == nil {
		return x == y
	}
	return x.Algorithm() == y.Algorithm() && x.Digits() == y.Digits() && x.Period() == y.Period() &&
		bytes.Equal(x.Secret(), y.Secret())
}

// CompareImport says of each of accounts, which are validated and named as they
// would be alone, whether the store has it, and writes nothing. One is here if an
// account with its username has one of its sites. A new one whose name is taken
// gets a number. The secret of an account is read only to compare such a login.
func (s *Service) CompareImport(ctx context.Context, accounts []Account) ([]Imported, error) {
	stored, err := s.List(ctx, "")
	if err != nil {
		return nil, err
	}
	taken := make(map[string]bool, len(stored)+len(accounts))
	byUsername := map[string][]AccountSummary{}
	for _, a := range stored {
		taken[a.Alias] = true
		// What a command prints is not known here.
		if !a.UsernameFromCommand {
			key := strings.ToLower(a.Username)
			byUsername[key] = append(byUsername[key], a)
		}
	}
	imported := make([]Imported, len(accounts))
	// The first of each login of the file, by username.
	firsts := map[string][]*Imported{}
	for i, a := range accounts {
		in := &imported[i]
		in.Account = a
		key := strings.ToLower(a.Username)
		n := slices.IndexFunc(firsts[key], func(first *Imported) bool {
			return sameValues(a, first.Account) && slices.ContainsFunc(a.Origins, func(site string) bool {
				return slices.Contains(first.Account.Origins, site)
			})
		})
		if n < 0 {
			firsts[key] = append(firsts[key], in)
			continue
		}
		in.Twice = true
		first := &firsts[key][n].Account
		for _, site := range a.Origins {
			if !slices.Contains(first.Origins, site) && len(first.Origins) < maxMergedSites {
				first.Origins = append(slices.Clip(first.Origins), site)
			}
		}
	}
	for i := range imported {
		in := &imported[i]
		if in.Twice {
			continue
		}
		for _, here := range byUsername[strings.ToLower(in.Account.Username)] {
			if !here.sharesSite(in.Account.Origins) {
				continue
			}
			differs, err := s.differs(ctx, here, in.Account)
			if err != nil {
				return nil, OfAccount(here.Alias, remedied(here.Alias, s.Reach, err))
			}
			if in.Here == nil || len(differs) == 0 {
				in.Here, in.Differs = &here, differs
			}
			if len(differs) == 0 {
				break
			}
		}
		if in.Here != nil {
			continue
		}
		base := in.Account.Alias
		for n := 2; taken[in.Account.Alias]; n++ {
			in.Account.Alias = NumberName(base, n)
		}
		taken[in.Account.Alias] = true
	}
	return imported, nil
}

// differs names the values of the login that the account here does not have. An
// account whose password comes from a command has the login, and one whose codes
// come from a command has its TOTP secret.
func (s *Service) differs(ctx context.Context, here AccountSummary, login Account) ([]string, error) {
	old, err := s.Reveal(ctx, here)
	if err != nil || old.PasswordCommand != "" {
		return nil, err
	}
	var differs []string
	if login.Password != "" && login.Password != old.Password {
		differs = append(differs, FieldPassword)
	}
	if login.TOTP != nil && old.TOTPCommand == "" && !sameTOTP(login, old) {
		differs = append(differs, FieldTOTP)
	}
	return differs, nil
}

// Import writes one login that CompareImport returned. A new one is added, and
// replaces no account. Of one that differs, the password and TOTP secret of the
// file go into the account here, which keeps everything else, under one lock; it
// fails with ErrChanged if the account was saved since it was compared.
// allowHTTP is that of Save, for a new one.
func (s *Service) Import(ctx context.Context, in Imported, allowHTTP bool) error {
	switch {
	case in.Twice || in.Here != nil && len(in.Differs) == 0:
		return errors.New("the store has this login already")
	case in.Here == nil:
		_, err := s.SaveIf(ctx, in.Account, allowHTTP, func(old *AccountSummary) error {
			if old != nil {
				return ErrChanged
			}
			return nil
		})
		return err
	}
	edit := Edit{Account: Account{Alias: in.Here.Alias, Origins: in.Here.Origins, CreatedVia: CreatedViaCLI}}
	for _, name := range in.Differs {
		switch name {
		case FieldPassword:
			edit.Account.Password = in.Account.Password
		case FieldTOTP:
			edit.Account.TOTP = in.Account.TOTP
		}
	}
	for _, name := range in.Here.Fields {
		// An edit keeps a passkey whatever it is told.
		if name != FieldPasskey && !slices.Contains(in.Differs, name) {
			edit.Keep = append(edit.Keep, name)
		}
	}
	// No queue: the name stays.
	_, err := s.Edit(ctx, *in.Here, edit, nil)
	return err
}
