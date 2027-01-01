package vault

// Accounts of another manager's export, beside those of the store. Unlike a
// backup's they are not trusted to be whole: nothing of an account here is
// replaced but its password and TOTP secret.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
	// NotGiven names what the file has of the login that the account here does not
	// have and is not given: sites, fields, and a TOTP secret.
	NotGiven []string
	// Twice says that an earlier login of the file is this one, which has its
	// sites.
	Twice bool
	// SitesOver says that the login, twice in the file, has more sites than one
	// can gather, and that some are left out.
	SitesOver bool
}

func sameTOTP(a, b Account) bool {
	x, y := a.TOTP, b.TOTP
	if x == nil || y == nil {
		return x == y
	}
	return x.Algorithm() == y.Algorithm() && x.Digits() == y.Digits() && x.Period() == y.Period() &&
		bytes.Equal(x.Secret(), y.Secret())
}

// mergeKey is what two logins of a file that are one have alike, one site at a
// time.
type mergeKey struct{ username, password, rest, site string }

func keyOf(a Account) mergeKey {
	var rest strings.Builder
	if t := a.TOTP; t != nil {
		fmt.Fprintf(&rest, "%v %d %v %q", t.Algorithm(), t.Digits(), t.Period(), t.Secret())
	}
	for _, name := range slices.Sorted(maps.Keys(a.SecretValues)) {
		fmt.Fprintf(&rest, " %q=%q", name, a.SecretValues[name])
	}
	return mergeKey{username: strings.ToLower(a.Username), password: a.Password, rest: rest.String()}
}

// mergeTwice marks each login that an earlier one of the file is, and gives the
// earlier one its sites.
func mergeTwice(imported []Imported) {
	firsts := map[mergeKey]*Imported{}
	for i := range imported {
		in := &imported[i]
		key := keyOf(in.Account)
		at := func(site string) mergeKey { key.site = site; return key }
		var first *Imported
		for _, site := range in.Account.Origins {
			if first = firsts[at(site)]; first != nil {
				break
			}
		}
		if first == nil {
			for _, site := range in.Account.Origins {
				firsts[at(site)] = in
			}
			continue
		}
		in.Twice = true
		for _, site := range in.Account.Origins {
			switch {
			case slices.Contains(first.Account.Origins, site):
			case len(first.Account.Origins) >= MaxSites:
				first.SitesOver = true
			default:
				first.Account.Origins = append(slices.Clip(first.Account.Origins), site)
				if firsts[at(site)] == nil {
					firsts[at(site)] = first
				}
			}
		}
	}
}

// storedLogins are the accounts of the store by what a login of a file is
// matched on, so that no login is held against every account.
type storedLogins struct {
	bySite map[[2]string][]*AccountSummary // by username and site
	// patterns are those with a pattern, by username.
	patterns map[string][]*AccountSummary
}

func newStoredLogins(stored []AccountSummary) storedLogins {
	logins := storedLogins{map[[2]string][]*AccountSummary{}, map[string][]*AccountSummary{}}
	for i := range stored {
		a := &stored[i]
		// What a command prints is not known here.
		if a.UsernameFromCommand {
			continue
		}
		username := strings.ToLower(a.Username)
		for _, site := range a.Origins {
			logins.bySite[[2]string{username, site}] = append(logins.bySite[[2]string{username, site}], a)
		}
		if slices.ContainsFunc(a.Origins, func(o string) bool { return strings.Contains(o, "*") }) {
			logins.patterns[username] = append(logins.patterns[username], a)
		}
	}
	return logins
}

// of are the accounts with the login's username and one of its sites, by name.
func (l storedLogins) of(login Account) []*AccountSummary {
	username := strings.ToLower(login.Username)
	var found []*AccountSummary
	for _, site := range login.Origins {
		found = append(found, l.bySite[[2]string{username, site}]...)
		for _, a := range l.patterns[username] {
			if a.Matches(site) {
				found = append(found, a)
			}
		}
	}
	slices.SortFunc(found, func(a, b *AccountSummary) int { return strings.Compare(a.Alias, b.Alias) })
	return slices.Compact(found)
}

// CompareImport says of each of accounts, which are validated and named as they
// would be alone, whether the store has it, and writes nothing. One is here if an
// account with its username has one of its sites and its password and TOTP
// secret. It differs if such an account does not, unless the account is another
// login of the file, or already differs from an earlier one: then it is new, as
// it would be in an empty store, so that an import that stopped adds the rest. A
// new one whose name is taken gets a number. The secret of an account is read
// only to compare such a login.
//
// With addOnly, an account with the login's username and one of its sites has it,
// whatever its values, and one login of the file at most, so that an import that
// stopped still adds the rest. No secret is read, so that nothing tells what an
// account holds, not even the time this takes.
func (s *Service) CompareImport(ctx context.Context, accounts []Account, addOnly bool) ([]Imported, error) {
	listing, err := s.List(ctx, "")
	if err != nil {
		return nil, err
	}
	// One that cannot be read could be a login of the file, which would then be
	// added a second time.
	stored, err := listing.Whole()
	if err != nil {
		return nil, err
	}
	imported := make([]Imported, len(accounts))
	for i, a := range accounts {
		imported[i].Account = a
	}
	mergeTwice(imported)

	logins := newStoredLogins(stored)
	secrets := map[string]Account{} // of the accounts compared, by name
	// claimed are the accounts that a login of the file is, or differs from.
	claimed := map[string]bool{}
	differing := make([][]*AccountSummary, len(imported))
	// Every login first takes an account with its very sites, so that none takes
	// another's by a site that the two share.
	for _, same := range []bool{true, false} {
		for i := range imported {
			in := &imported[i]
			if in.Twice || in.Here != nil {
				continue
			}
			for _, here := range logins.of(in.Account) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if sameSites(here.Origins, in.Account.Origins) != same {
					continue
				}
				if addOnly {
					if claimed[here.Alias] {
						continue
					}
					in.Here = here
					claimed[here.Alias] = in.Account.Password != "" || in.Account.TOTP != nil
					break
				}
				old, read := secrets[here.Alias]
				if !read {
					if old, err = s.Reveal(ctx, *here); err != nil {
						return nil, OfAccount(here.Alias, remedied(here.Alias, s.Reach, err))
					}
					secrets[here.Alias] = old
				}
				if len(differs(old, in.Account)) > 0 {
					differing[i] = append(differing[i], here)
					continue
				}
				in.Here, in.NotGiven = here, notGiven(old, *here, in.Account)
				// A login with neither is every account's, and claims none.
				if in.Account.Password != "" || in.Account.TOTP != nil {
					claimed[here.Alias] = true
				}
				break
			}
		}
	}

	taken := make(map[string]bool, len(stored)+len(accounts))
	for _, a := range stored {
		taken[a.Alias] = true
	}
	number := map[string]int{} // the next to try, by name
	for i := range imported {
		in := &imported[i]
		if in.Twice || in.Here != nil {
			continue
		}
		if n := slices.IndexFunc(differing[i], func(a *AccountSummary) bool { return !claimed[a.Alias] }); n >= 0 {
			here := differing[i][n]
			claimed[here.Alias] = true
			old := secrets[here.Alias]
			in.Here, in.Differs, in.NotGiven = here, differs(old, in.Account), notGiven(old, *here, in.Account)
			continue
		}
		base := in.Account.Alias
		for n := max(number[base], 2); taken[in.Account.Alias]; n++ {
			in.Account.Alias, number[base] = NumberName(base, n), n+1
		}
		taken[in.Account.Alias] = true
	}
	return imported, nil
}

// sameSites says whether the two have the same sites, in any order.
func sameSites(a, b []string) bool {
	return len(a) == len(b) && !slices.ContainsFunc(b, func(site string) bool { return !slices.Contains(a, site) })
}

// differs names the values of the login that the account does not have. An
// account whose password comes from a command has the login, and one whose codes
// come from a command has its TOTP secret.
func differs(old, login Account) []string {
	if old.PasswordCommand != "" {
		return nil
	}
	var differs []string
	if login.Password != "" && login.Password != old.Password {
		differs = append(differs, FieldPassword)
	}
	if login.TOTP != nil && old.TOTPCommand == "" && !sameTOTP(login, old) {
		differs = append(differs, FieldTOTP)
	}
	return differs
}

// notGiven names what else the login has that the account does not: sites,
// fields of another value or none, and, beside a password command, the TOTP
// secret.
func notGiven(old Account, here AccountSummary, login Account) []string {
	var left []string
	for _, site := range login.Origins {
		if !slices.Contains(here.Origins, site) && !here.Matches(site) {
			left = append(left, "the site "+site)
		}
	}
	var fields []string
	for name, value := range login.SecretValues {
		has := false
		for _, values := range []map[string]string{old.Values, old.SecretValues} {
			for other, kept := range values {
				has = has || strings.EqualFold(name, other) && value == kept
			}
		}
		if !has {
			fields = append(fields, fmt.Sprintf("the field %q", name))
		}
	}
	slices.Sort(fields)
	left = append(left, fields...)
	if old.PasswordCommand != "" && login.TOTP != nil && old.TOTPCommand == "" && !sameTOTP(login, old) {
		left = append(left, "the TOTP secret")
	}
	return left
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
