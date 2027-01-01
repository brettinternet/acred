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
	"unicode/utf8"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/passkey"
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
	// Differs names what differs from the account here, in words and without any
	// value.
	Differs []string
	// Commands says that the account runs commands when it is filled, and Tokens
	// names the tokens they get, sorted. MissingTokens are those of them that the
	// store here has none of.
	Commands              bool
	Tokens, MissingTokens []string
	// Websites are the domains that restoring it newly lets agents use it
	// anywhere on.
	Websites []string
	// LosesPasskey is the passkey here that replacing the account loses, or nil.
	LosesPasskey *PasskeyInfo

	item Item
}

// LoosensAgents reports whether replacing the account here lets agents do more
// with it than they may now.
func (i Incoming) LoosensAgents() bool {
	return i.Here != nil && LetsAgentsDoMore(i.Here.Agents, i.Account.Agents)
}

// Export returns every account of the store as an item, sorted by alias, or none
// if any of them is one that a restore would refuse: what is returned is
// everything. See Item.read for what is refused; check, if not nil, is asked of
// each account too. reach is what an acred command must add to reach this store,
// for the remedies. No save lands while it reads. A token is not an account, and
// is left out: it can be made again where it came from.
func (s *Service) Export(ctx context.Context, reach string, check func(Account) error) ([]Item, error) {
	unlock, err := s.Store.Lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	account := func(name string) bool { return !strings.HasPrefix(name, tokenPrefix) }
	records, unreadable, err := s.records(ctx, account)
	if err == nil {
		err = everyAccount(unreadable)
	}
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(records))
	for _, r := range records {
		if !account(r.Alias) {
			continue
		}
		item := Item{Alias: r.Alias}
		if item.Metadata, item.Secret, err = s.Store.Get(ctx, r.Alias); err != nil {
			return nil, OfAccount(r.Alias, mapNotFound(r.Alias, err))
		}
		account, _, err := item.read()
		// Unlike one from a store's summary, this one has no remedy yet.
		if errors.Is(err, errPasskeyFieldName) {
			err = passkeyFieldRemedy(r.Alias, reach, err)
		}
		if err != nil {
			return nil, OfAccount(r.Alias, remedied(r.Alias, reach, err))
		}
		if check != nil {
			if err := check(account); err != nil {
				return nil, OfAccount(r.Alias, err)
			}
		}
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b Item) int { return strings.Compare(a.Alias, b.Alias) })
	return items, nil
}

// Names returns the names of every account, sorted, without reading a secret. It
// refuses where an account cannot be read, as Export does.
func (s *Service) Names(ctx context.Context) ([]string, error) {
	listing, err := s.ListOf(ctx, "", func(string) bool { return true })
	if err == nil {
		err = everyAccount(listing.Unreadable)
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, len(listing.Accounts))
	for i, a := range listing.Accounts {
		names[i] = a.Alias
	}
	return names, nil
}

// Account is the account that an item holds.
func (i Item) Account() (Account, error) {
	account, _, err := i.read()
	return account, err
}

// errPasskeyKey is a passkey that no sign-in could use.
var errPasskeyKey = errors.New("this account's passkey has a private key that acred cannot sign with")

// remedied adds to err, which is why an account of this store cannot be read or
// taken into a backup, what to do about it. A store's own failures say that
// already. What is not read here may be what a newer acred saved.
func remedied(alias, reach string, err error) error {
	if _, coded := errors.AsType[*acrederr.Error](err); coded || errors.Is(err, errPasskeyFieldName) {
		return err
	}
	// No command of acred's finds an account under a name that it refuses.
	if ValidateAlias(alias) != nil {
		return fmt.Errorf("%w; %s", err, NoCommand)
	}
	if errors.Is(err, ErrName) {
		return fmt.Errorf("%w; rename it: %s", err,
			AccountCommand("acred account edit", alias, " --name <new name>"+reach))
	}
	rm := AccountCommand("acred account rm", alias, reach)
	remedy := "remove it with " + rm + " and add it again"
	if errors.Is(err, errPasskeyKey) {
		remedy = "replace the passkey with " + AccountCommand("acred fill", alias, reach+" --only new-passkey") +
			", or remove the account with " + rm
	}
	return fmt.Errorf("%w; update acred if a newer one saved it, or %s", err, remedy)
}

// read is the one rule for what a backup holds and a restore takes, so that
// acred writes no file that it then refuses: the item must read as one of a
// store does, under a name that a save takes, with values of the form a save
// requires. What a save refuses of a new account that one there may hold, a
// wildcard at a public suffix or a control character in a password, is not asked
// of it.
func (i Item) read() (Account, AccountSummary, error) {
	// Decoding would change what is not UTF-8 without a word.
	if !utf8.Valid(i.Metadata) || !utf8.Valid(i.Secret) {
		return Account{}, AccountSummary{}, errors.New("this account's documents are not UTF-8")
	}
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
	// As a sign-in reads the key.
	if k := account.Passkey; k != nil {
		if _, err := passkey.Sign(k.RPID, k.Algorithm, k.PrivateKey, nil, false, k.BackupEligible); err != nil {
			return account, summary, errPasskeyKey
		}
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
	// Last, since a rename, its remedy, reads the rest.
	return account, summary, ValidateNewAlias(i.Alias)
}

// OfAccount says which of several accounts err is about, which a message about
// one account does not.
func OfAccount(alias string, err error) error {
	return Explain(fmt.Sprintf("account %q", alias), err)
}

// Compare says what restoring each of items would change, and writes nothing.
// It refuses them all if one of them, or the account here of one of their names,
// cannot be read.
func (s *Service) Compare(ctx context.Context, reach string, items []Item) ([]Incoming, error) {
	incoming := make([]Incoming, 0, len(items))
	for _, item := range items {
		account, summary, err := item.read()
		if err != nil {
			fix := "update acred if a newer one made the file, or back the account up again"
			if errors.Is(err, ErrName) {
				fix = "rename it where it was backed up, and back up again"
			}
			return nil, Explain(fmt.Sprintf("account %q in the backup", item.Alias), fmt.Errorf("%w; %s", err, fix))
		}
		in := Incoming{
			Account: summary, item: item,
			Commands: account.HasCommand(),
			Tokens:   slices.Compact(slices.Sorted(maps.Values(account.Tokens))),
		}
		for _, name := range in.Tokens {
			saved, err := s.TokenVersion(ctx, name)
			// A damaged one is as one that is not there: it has to be saved again.
			if err != nil && !errors.Is(err, ErrDamaged) {
				return nil, OfAccount(item.Alias, err)
			}
			if saved == nil {
				in.MissingTokens = append(in.MissingTokens, name)
			}
		}
		if in.Here, err = s.Current(ctx, item.Alias); err != nil {
			return nil, OfAccount(item.Alias, remedied(item.Alias, reach, err))
		}
		if in.Here != nil {
			here := Item{Alias: item.Alias}
			if here.Metadata, here.Secret, err = s.Store.Get(ctx, item.Alias); err != nil {
				return nil, OfAccount(item.Alias, mapNotFound(item.Alias, err))
			}
			old, _, err := decodeAccount(here.Alias, here.Metadata, here.Secret)
			if err != nil {
				return nil, OfAccount(item.Alias, remedied(item.Alias, reach, err))
			}
			// Previous passwords alone are no difference: nothing says that there are any.
			in.Same = sameDocument(here.Metadata, item.Metadata, "saved_at") && sameDocument(here.Secret, item.Secret, "previous")
			if !in.Same {
				in.Differs = differences(old, account)
			}
			if k := old.Passkey; k != nil && (account.Passkey == nil || !bytes.Equal(k.PrivateKey, account.Passkey.PrivateKey)) {
				in.LosesPasskey = in.Here.Passkey
			}
		}
		// A restore takes the choices of the file, so a site with none here is
		// website, not what the account here has.
		in.Websites = account.NewlyForAgents(in.Here)
		incoming = append(incoming, in)
	}
	return incoming, nil
}

// differences names what of an account of a backup is not as the account here
// has it. It names fields, and no value.
func differences(here, in Account) []string {
	var differs []string
	add := func(what string, differ bool) {
		if differ {
			differs = append(differs, what)
		}
	}
	add("username", here.Username != in.Username || here.UsernameCommand != in.UsernameCommand)
	add("password", here.Password != in.Password || here.PasswordCommand != in.PasswordCommand)
	add("TOTP secret", !sameTOTP(here, in) || here.TOTPCommand != in.TOTPCommand)
	add("passkey", !reflect.DeepEqual(here.Passkey, in.Passkey))
	add("sites", !slices.Equal(here.Origins, in.Origins))
	add("website choices", !maps.Equal(here.Match, in.Match))
	add("page to open", here.Page != in.Page)
	var names []string
	for _, values := range []map[string]string{here.Values, here.SecretValues, in.Values, in.SecretValues} {
		names = append(names, slices.Collect(maps.Keys(values))...)
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		a, plain := here.Values[name]
		b, other := in.Values[name]
		x, secret := here.SecretValues[name]
		y, theirs := in.SecretValues[name]
		add(fmt.Sprintf("the field %q", name), a != b || plain != other || x != y || secret != theirs)
	}
	add("setting for agents", here.Agents != in.Agents)
	add("tokens", !maps.Equal(here.Tokens, in.Tokens))
	add("where it was saved", here.CreatedVia != in.CreatedVia)
	if len(differs) == 0 {
		differs = []string{"other details"}
	}
	return differs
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
// Once stop, which may be nil, is closed, it writes no further account.
func (s *Service) Restore(ctx context.Context, chosen []Incoming, stop <-chan struct{}) (int, error) {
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
		select {
		case <-stop:
			return n, context.Canceled
		default:
		}
		if err := s.Store.Put(finish, in.item.Alias, in.item.Metadata, in.item.Secret); err != nil {
			return n, OfAccount(in.item.Alias, err)
		}
	}
	return len(chosen), nil
}
