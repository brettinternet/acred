package vault

// Whole items, as a backup takes them and a restore writes them back.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/brettinternet/acred/internal/totp"
)

// Item is an account as a store holds it. It never prints its values.
type Item struct {
	Alias            string
	Metadata, Secret []byte
}

// Format redacts the values under every verb.
func (i Item) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte("vault.Item{" + strconv.Quote(i.Alias) + ", [redacted]}"))
}

// Incoming is an item of a backup beside the account this store has under its
// name, which is what a restore of it would change.
type Incoming struct {
	Account AccountSummary  // as the backup has it
	Here    *AccountSummary // nil if the store has no account of the name
	// Same says that the account here differs in nothing but when it was saved.
	Same bool
	// Commands says that the account runs commands when it is filled, and Tokens
	// names the tokens they get, sorted. MissingTokens are those of them that the
	// store here has none of.
	Commands              bool
	Tokens, MissingTokens []string
	// LosesPasskey is the passkey here that replacing the account loses, or nil.
	LosesPasskey *PasskeyInfo

	item Item
}

// LoosensAgents reports whether replacing the account here lets agents do more
// with it than they may now.
func (i Incoming) LoosensAgents() bool {
	return i.Here != nil && LetsAgentsDoMore(i.Here.Agents, i.Account.Agents)
}

// Export returns every account of the store as an item, sorted by alias, or none if any of
// them is one that a restore would refuse: what is returned is everything. No
// save lands while it reads. See Item.read for what is refused. A token is not
// an account, and is left out: it can be made again where it came from.
func (s *Service) Export(ctx context.Context) ([]Item, error) {
	unlock, err := s.Store.Lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	records, err := s.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(records))
	for _, r := range records {
		if strings.HasPrefix(r.Alias, tokenPrefix) {
			continue
		}
		item := Item{Alias: r.Alias}
		if item.Metadata, item.Secret, err = s.Store.Get(ctx, r.Alias); err != nil {
			return nil, OfAccount(r.Alias, mapNotFound(r.Alias, err))
		}
		if _, _, err := item.read(); err != nil {
			return nil, OfAccount(r.Alias, err)
		}
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b Item) int { return strings.Compare(a.Alias, b.Alias) })
	return items, nil
}

// read is the one rule for what a backup holds and a restore takes, so that
// acred writes no file that it then refuses: the item must read as one of a
// store does, under a name that no other kind of item has, with values that a
// save could have written. What a save refuses of a new account and a later
// build may judge otherwise, a wildcard at a public suffix or an invisible
// character in a name, is not asked of one that is there already.
func (i Item) read() (Account, AccountSummary, error) {
	// A name holds no "/", so a file can write to no other item of the store.
	if err := ValidateAlias(i.Alias); err != nil {
		return Account{}, AccountSummary{}, err
	}
	account, summary, err := decodeAccount(i.Alias, i.Metadata, i.Secret)
	if err == nil {
		err = account.checkValues()
	}
	if err != nil {
		return account, summary, err
	}
	// A fill takes the digits and period of a code from the metadata, and reads
	// the command for a username only where the metadata says there is one.
	hasTOTP := account.TOTP != nil || account.TOTPCommand != ""
	if (summary.TOTPDigits != 0) != hasTOTP || summary.UsernameFromCommand != (account.UsernameCommand != "") ||
		account.TOTPCommand != "" &&
			(summary.TOTPDigits != totp.DefaultDigits || summary.TOTPPeriod != totp.DefaultPeriod) {
		return account, summary, errors.New("this account's metadata and secret disagree")
	}
	// Decoding reads a setting for agents that it does not know as deny, which a
	// restore would write back as it was.
	var m metadata
	if err := decodeStrict(i.Metadata, &m); err != nil {
		return account, summary, err
	}
	if m.Agents != "" && !ValidAgents(m.Agents) {
		return account, summary, errors.New("this account's setting for agents is not one this version of acred knows")
	}
	return account, summary, nil
}

// OfAccount says which of several accounts err is about, which a message about
// one account does not.
func OfAccount(alias string, err error) error {
	return Explain(fmt.Sprintf("account %q", alias), err)
}

// Compare says what restoring each of items would change, and writes nothing.
// It refuses them all if one of them, or the account here of one of their names,
// cannot be read.
func (s *Service) Compare(ctx context.Context, items []Item) ([]Incoming, error) {
	incoming := make([]Incoming, 0, len(items))
	for _, item := range items {
		account, summary, err := item.read()
		if err != nil {
			return nil, Explain(fmt.Sprintf("account %q in the backup", item.Alias), err)
		}
		in := Incoming{
			Account: summary, item: item,
			Commands: account.HasCommand(),
			Tokens:   slices.Compact(slices.Sorted(maps.Values(account.Tokens))),
		}
		for _, name := range in.Tokens {
			saved, err := s.TokenVersion(ctx, name)
			if err != nil {
				return nil, OfAccount(item.Alias, err)
			}
			if saved == nil {
				in.MissingTokens = append(in.MissingTokens, name)
			}
		}
		if in.Here, err = s.Current(ctx, item.Alias); err != nil {
			return nil, OfAccount(item.Alias, err)
		}
		if in.Here != nil {
			here := Item{Alias: item.Alias}
			if here.Metadata, here.Secret, err = s.Store.Get(ctx, item.Alias); err != nil {
				return nil, OfAccount(item.Alias, mapNotFound(item.Alias, err))
			}
			old, _, err := decodeAccount(here.Alias, here.Metadata, here.Secret)
			if err != nil {
				return nil, OfAccount(item.Alias, err)
			}
			in.Same = sameDocument(here.Metadata, item.Metadata, "saved_at") && sameDocument(here.Secret, item.Secret, "")
			if k := old.Passkey; k != nil && (account.Passkey == nil || !bytes.Equal(k.PrivateKey, account.Passkey.PrivateKey)) {
				in.LosesPasskey = in.Here.Passkey
			}
		}
		incoming = append(incoming, in)
	}
	return incoming, nil
}

// sameDocument reports whether two JSON objects hold the same, apart from the
// key except.
func sameDocument(a, b []byte, except string) bool {
	var x, y map[string]any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	delete(x, except)
	delete(y, except)
	return reflect.DeepEqual(x, y)
}

// Restore writes each of chosen, as it was backed up, over the account here of
// its name. It writes none unless every account here is still the one Compare
// saw. It returns how many it wrote, which is fewer than all only with an error.
func (s *Service) Restore(ctx context.Context, chosen []Incoming) (int, error) {
	unlock, err := s.Store.Lock(ctx)
	if err != nil {
		return 0, err
	}
	defer unlock()
	for _, in := range chosen {
		now, err := s.Current(ctx, in.item.Alias)
		if err != nil {
			return 0, OfAccount(in.item.Alias, err)
		}
		if (now == nil) != (in.Here == nil) || now != nil && !now.SavedAt.Equal(in.Here.SavedAt) {
			return 0, fmt.Errorf("account %q changed after it was listed; run the restore again", in.item.Alias)
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	// What is begun is finished, whoever stops waiting.
	finish := context.WithoutCancel(ctx)
	for n, in := range chosen {
		if err := s.Store.Put(finish, in.item.Alias, in.item.Metadata, in.item.Secret); err != nil {
			return n, OfAccount(in.item.Alias, err)
		}
	}
	return len(chosen), nil
}
