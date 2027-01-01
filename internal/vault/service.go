package vault

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/origin"
)

// Service reads and writes whole accounts in a Store.
type Service struct {
	Store Store
	// Now is the clock for SavedAt. Nil means time.Now.
	Now func() time.Time
	// Seen, if set, is told of each stored item that a read of the accounts
	// showed, with its sites where the read said them.
	Seen func(alias string, origins []string)
	// Reach is what an acred command must add to reach Store, for remedies.
	Reach string
}

// Save validates a whole account and creates or replaces its item in one write.
// allowHTTP permits http origins on hosts that are not loopback; it is checked
// only here. Apart from SetPasskey, SetAgents, SetMatch, AddSite, and Rename,
// there is deliberately no way to change part of an account: Edit replaces all
// of it, and only keeps what it is told to.
func (s *Service) Save(ctx context.Context, a Account, allowHTTP bool) error {
	_, err := s.SaveIf(ctx, a, allowHTTP, nil)
	return err
}

// SaveIf is Save, returning the summary of what it wrote. A non-nil check is
// given the account that would be replaced, or nil if there is none, and its
// error refuses the save. No other save lands between that check and the write.
// An account with no setting for agents keeps that of the one it replaces, and a
// site with no choice keeps the one it had there.
func (s *Service) SaveIf(ctx context.Context, a Account, allowHTTP bool, check func(old *AccountSummary) error) (AccountSummary, error) {
	var none AccountSummary
	a, err := a.Validate(allowHTTP)
	if err != nil {
		return none, err
	}
	unlock, err := s.Store.Lock(ctx)
	if err != nil {
		return none, err
	}
	defer unlock()
	old, err := s.Current(ctx, a.Alias)
	if err != nil {
		return none, err
	}
	if check != nil {
		if err := check(old); err != nil {
			return none, err
		}
	}
	if a.Agents == "" && old != nil {
		a.Agents = old.Agents
	}
	a = a.Inheriting(old)
	a.SavedAt = s.now()
	a.Previous = nil
	// One saved in an earlier form, which cannot be read, has none.
	if old != nil && old.CheckFillable() == nil {
		// One that cannot be read is not saved over, which would lose what it keeps.
		before, err := s.Reveal(ctx, *old)
		if err != nil {
			return none, OfAccount(a.Alias, remedied(a.Alias, s.Reach, err))
		}
		a.keepPrevious(before)
	}
	meta, sec, err := a.encode()
	if err != nil {
		return none, err
	}
	if err := s.Store.Put(ctx, a.Alias, meta, sec); err != nil {
		return none, err
	}
	return decodeSummary(a.Alias, meta)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// change rewrites the account that summary describes as edit leaves it, in one
// write under the save lock. It fails if the account was replaced since summary
// was read. With an error for which MayBeWritten, it returns the summary of what
// it wrote.
func (s *Service) change(ctx context.Context, summary AccountSummary, edit func(*Account)) (AccountSummary, error) {
	var none AccountSummary
	unlock, err := s.Store.Lock(ctx)
	if err != nil {
		return none, err
	}
	defer unlock()
	account, err := s.Reveal(ctx, summary)
	if err != nil {
		return none, err
	}
	edit(&account)
	account.SavedAt = s.now()
	meta, sec, err := account.encode()
	if err != nil {
		return none, err
	}
	if err := s.Store.Put(ctx, account.Alias, meta, sec); err != nil {
		if MayBeWritten(err) {
			written, _ := decodeSummary(account.Alias, meta) // of what was just encoded
			return written, err
		}
		return none, err
	}
	return decodeSummary(account.Alias, meta)
}

// SetAgents gives the account that summary describes the setting for agents,
// and keeps the rest of it. It fails if the account was replaced since summary
// was read.
func (s *Service) SetAgents(ctx context.Context, summary AccountSummary, agents string) (AccountSummary, error) {
	if !ValidAgents(agents) {
		return AccountSummary{}, fmt.Errorf("the setting for agents must be %s, %s, or %s", AgentsAllow, AgentsConfirm, AgentsDeny)
	}
	return s.change(ctx, summary, func(a *Account) { a.Agents = agents })
}

// CheckKey reports why the store's key cannot be used, for a store that has a
// key of acred's to check.
func (s *Service) CheckKey() error {
	if keyed, ok := s.Store.(interface{ CheckKey() error }); ok {
		return keyed.CheckKey()
	}
	return nil
}

// Unopened is the account alias as one that cannot be read, where err, from
// reading its secret or a token it names, is about that item. Any other failure,
// such as a locked keyring, is not one account's.
func (s *Service) Unopened(alias string, err error) (Unreadable, bool) {
	_, coded := errors.AsType[*acrederr.Error](err)
	if coded && !errors.Is(err, ErrDamaged) && !errors.Is(err, fs.ErrPermission) || errors.Is(err, ErrReplaced) {
		return Unreadable{}, false
	}
	u := Unreadable{Name: alias, Err: OfAccount(alias, remedied(alias, s.Reach, err))}
	if path, ok := errors.AsType[*fs.PathError](err); ok {
		u.File = path.Path
	}
	return u, true
}

// NoneOpen is the failure of a store in which no account's secret opens, which
// is one of its key. It is nil for a store that has no key of acred's.
func (s *Service) NoneOpen() error {
	if keyed, ok := s.Store.(interface{ noneOpen() error }); ok {
		return keyed.noneOpen()
	}
	return nil
}

// summary decodes an item's metadata. A store that knows what an unreadable one
// means says so.
func (s *Service) summary(alias string, metadata []byte) (AccountSummary, error) {
	summary, err := decodeSummary(alias, metadata)
	if errors.Is(err, errPasskeyFieldName) {
		return summary, passkeyFieldRemedy(alias, s.Reach, err)
	}
	if store, ok := s.Store.(interface{ undecodable(string) error }); ok && err != nil {
		err = store.undecodable(alias)
	}
	return summary, err
}

// Lookup returns an account's summary without reading its secret.
func (s *Service) Lookup(ctx context.Context, alias string) (AccountSummary, error) {
	if err := ValidateAlias(alias); err != nil {
		return AccountSummary{}, unknownAccount(alias, err)
	}
	meta, err := s.Store.Metadata(ctx, alias)
	if err != nil {
		return AccountSummary{}, mapNotFound(alias, err)
	}
	summary, err := s.summary(alias, meta)
	s.saw(alias, summary.Origins)
	return summary, err
}

// saw tells Seen of a stored item that a read showed.
func (s *Service) saw(alias string, origins []string) {
	if s.Seen != nil {
		s.Seen(alias, origins)
	}
}

// Current is Lookup of an alias that need not have an account, which is nil.
func (s *Service) Current(ctx context.Context, alias string) (*AccountSummary, error) {
	switch summary, err := s.Lookup(ctx, alias); {
	case err == nil:
		return &summary, nil
	case acrederr.IsCode(err, acrederr.UnknownAccount):
		return nil, nil
	default:
		return nil, err
	}
}

// ErrReplaced refuses to go on with an account that was changed since it was
// checked.
var ErrReplaced = errors.New("the account was replaced after it was checked; retry")

// Reveal reads the whole account that summary describes. It fails if the
// account was replaced since summary was read, so a new secret is never used
// under origins that were checked for the old one; the caller should retry.
func (s *Service) Reveal(ctx context.Context, summary AccountSummary) (Account, error) {
	if err := ValidateAlias(summary.Alias); err != nil {
		return Account{}, unknownAccount(summary.Alias, err)
	}
	meta, sec, err := s.Store.Get(ctx, summary.Alias)
	if err != nil {
		return Account{}, mapNotFound(summary.Alias, err)
	}
	a, cur, err := decodeAccount(summary.Alias, meta, sec)
	if err != nil {
		return Account{}, err
	}
	// The origins are compared too: a store may check its metadata against the
	// secret only in this read.
	if !cur.SavedAt.Equal(summary.SavedAt) || !slices.Equal(cur.Origins, summary.Origins) {
		return Account{}, ErrReplaced
	}
	return a, nil
}

// Delete removes an account. It does not land between the check and the write
// of a save.
func (s *Service) Delete(ctx context.Context, alias string) error {
	if err := ValidateAlias(alias); err != nil {
		return unknownAccount(alias, err)
	}
	unlock, err := s.lockToRemove(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return mapNotFound(alias, s.Store.Delete(ctx, alias))
}

// DeleteIf is Delete of the account that check accepts. No save lands between
// that check and the removal.
func (s *Service) DeleteIf(ctx context.Context, alias string, check func(AccountSummary) error) error {
	unlock, err := s.lockToRemove(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	old, err := s.Lookup(ctx, alias)
	if err != nil {
		return err
	}
	if err := check(old); err != nil {
		return err
	}
	// Not Delete, which takes the lock held here.
	return mapNotFound(alias, s.Store.Delete(ctx, alias))
}

// lockToRemove is the save lock for a removal. One cancelled while it waits says
// that nothing changed.
func (s *Service) lockToRemove(ctx context.Context) (func(), error) {
	unlock, err := s.Store.Lock(ctx)
	if err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		err = fmt.Errorf("the removal was cancelled before it wrote, so nothing changed: %w", err)
	}
	return unlock, err
}

// List returns account summaries sorted by alias without reading any secret.
// A non-empty pageURL keeps only the accounts that an agent may fill on its
// origin without asking; see Fitting for a person.
func (s *Service) List(ctx context.Context, pageURL string) (Listing, error) {
	return s.ListOf(ctx, pageURL, func(string) bool { return true })
}

// Listing is what a listing read of the accounts, and what it could not read.
type Listing struct {
	Accounts []AccountSummary // sorted by alias
	// Unreadable are the accounts and tokens that cannot be read, sorted by name
	// and file. A caller tells of them or refuses, and drops none without a word.
	Unreadable []Unreadable
}

// Unreadable is a stored item that a listing could not read.
type Unreadable struct {
	Name  string // of the account or token, or empty if the item does not show it
	Token bool
	File  string // of the file store's item, or empty
	Err   error  // why, and what to do about it
}

// Whole is the accounts, for a caller that none may be kept from: one that
// cannot be read is an *UnreadableError. A token is not an account.
func (l Listing) Whole() ([]AccountSummary, error) {
	if err := everyAccount(l.Unreadable); err != nil {
		return nil, err
	}
	return l.Accounts, nil
}

// everyAccount refuses if one of unreadable is an account.
func everyAccount(unreadable []Unreadable) error {
	for _, u := range unreadable {
		if !u.Token {
			return &UnreadableError{u.Err}
		}
	}
	return nil
}

// ListOf is List of the accounts whose name keep accepts. The metadata of the
// others is not decoded, and a store that reads them one by one passes over one
// it cannot read, so that no error names them. An item that cannot be read does
// not stop the listing: it is in Unreadable, whatever pageURL, since its sites
// cannot be read either. The error is a failure of the whole.
func (s *Service) ListOf(ctx context.Context, pageURL string, keep func(alias string) bool) (Listing, error) {
	var none Listing
	var pageOrigin string
	if pageURL != "" {
		var err error
		if pageOrigin, err = origin.Normalize(pageURL); err != nil {
			return none, err
		}
	}
	records, unreadable, err := s.records(ctx, keep)
	if err != nil {
		return none, err
	}
	summaries := make([]AccountSummary, 0, len(records))
	for _, r := range records {
		if strings.HasPrefix(r.Alias, tokenPrefix) {
			continue
		}
		if !keep(r.Alias) {
			continue
		}
		sum, err := s.summary(r.Alias, r.Metadata)
		if err != nil {
			unreadable = append(unreadable, Unreadable{Name: r.Alias, Err: remedied(r.Alias, s.Reach, err)})
			continue
		}
		if pageOrigin == "" || sum.Fit(pageOrigin, false).Allowed() {
			summaries = append(summaries, sum)
		}
	}
	slices.SortFunc(summaries, func(a, b AccountSummary) int { return strings.Compare(a.Alias, b.Alias) })
	slices.SortFunc(unreadable, func(a, b Unreadable) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.File, b.File))
	})
	return Listing{summaries, unreadable}, nil
}

// records is the store's listing, for a caller that takes only the names keep
// accepts, and may list others, so the caller still asks keep of each. A store
// that reads them one by one passes over one it cannot read that keep refuses,
// and returns the others it cannot read beside those it can.
func (s *Service) records(ctx context.Context, keep func(alias string) bool) ([]Record, []Unreadable, error) {
	var records []Record
	var unreadable []Unreadable
	var err error
	if store, ok := s.Store.(interface {
		listOf(context.Context, func(string) bool) ([]Record, []Unreadable, error)
	}); ok {
		records, unreadable, err = store.listOf(ctx, keep)
	} else {
		records, err = s.Store.List(ctx)
	}
	for _, r := range records {
		s.saw(r.Alias, nil)
	}
	for _, u := range unreadable {
		s.saw(u.Name, nil)
	}
	return records, unreadable, err
}

func mapNotFound(alias string, err error) error {
	if errors.Is(err, ErrNotFound) {
		return unknownAccount(alias, err)
	}
	return err
}

func unknownAccount(alias string, err error) error {
	return &acrederr.Error{
		Code:    acrederr.UnknownAccount,
		Message: "no account has this name",
		Details: map[string]any{"alias": alias},
		Err:     err,
	}
}
