package vault

// Whole items, as a backup takes them and a restore writes them back.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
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
	// Commands says that the account runs commands when it is filled.
	Commands bool
	// LosesPasskey is the passkey here that replacing the account loses, or nil.
	LosesPasskey *PasskeyInfo

	item Item
}

// LoosensAgents reports whether replacing the account here lets agents do more
// with it than they may now.
func (i Incoming) LoosensAgents() bool {
	return i.Here != nil && LetsAgentsDoMore(i.Here.Agents, i.Account.Agents)
}

// Export returns every item of the store, sorted by alias, or none if any of
// them is one that a restore would refuse: what is returned is everything. No
// save lands while it reads.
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
		item := Item{Alias: r.Alias}
		if item.Metadata, item.Secret, err = s.Store.Get(ctx, r.Alias); err != nil {
			return nil, ofItem(r.Alias, mapNotFound(r.Alias, err))
		}
		if _, err := item.check(); err != nil {
			return nil, ofItem(r.Alias, err)
		}
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b Item) int { return strings.Compare(a.Alias, b.Alias) })
	return items, nil
}

// check reads an item as a restore takes it: it must decode in this build and
// pass the checks of a save. Origins were checked against --allow-http when
// saved, so http is allowed.
func (i Item) check() (Account, error) {
	account, _, err := decodeAccount(i.Alias, i.Metadata, i.Secret)
	if err == nil {
		_, err = account.Validate(true)
	}
	if err != nil {
		return account, err
	}
	// Decoding reads a setting for agents that it does not know as deny, which a
	// restore would write back as it was.
	var m metadata
	if err := decodeStrict(i.Metadata, &m); err != nil {
		return account, err
	}
	if m.Agents != "" && !ValidAgents(m.Agents) {
		return account, errors.New("this acred does not know its setting for agents")
	}
	return account, nil
}

// ofItem says which account err is about.
func ofItem(alias string, err error) error {
	return Explain(fmt.Sprintf("account %q", alias), err)
}

// Compare says what restoring each of items would change, and writes nothing.
// It refuses them all if one fails the checks of a save, or if the account here
// of one of their names cannot be read.
func (s *Service) Compare(ctx context.Context, items []Item) ([]Incoming, error) {
	incoming := make([]Incoming, 0, len(items))
	for _, item := range items {
		account, err := item.check()
		if err != nil {
			return nil, Explain("the backup holds an account this acred cannot restore", ofItem(item.Alias, err))
		}
		summary, err := decodeSummary(item.Alias, item.Metadata)
		if err != nil {
			return nil, ofItem(item.Alias, err)
		}
		in := Incoming{
			Account: summary, item: item,
			Commands: account.UsernameCommand+account.PasswordCommand+account.TOTPCommand != "",
		}
		if in.Here, err = s.Current(ctx, item.Alias); err != nil {
			return nil, ofItem(item.Alias, err)
		}
		if in.Here != nil {
			here := Item{Alias: item.Alias}
			if here.Metadata, here.Secret, err = s.Store.Get(ctx, item.Alias); err != nil {
				return nil, ofItem(item.Alias, mapNotFound(item.Alias, err))
			}
			old, _, err := decodeAccount(here.Alias, here.Metadata, here.Secret)
			if err != nil {
				return nil, ofItem(item.Alias, err)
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
			return 0, ofItem(in.item.Alias, err)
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
			return n, ofItem(in.item.Alias, err)
		}
	}
	return len(chosen), nil
}
