package vault

import (
	"context"
	"errors"
	"fmt"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/totp"
)

// ErrNameTaken is a rename to a name that another account has.
var ErrNameTaken = errors.New("another account has the new name; nothing was renamed")

// Free returns ErrNameTaken if an account has the alias, readable or not, and
// the store's error if it cannot tell.
func (s *Service) Free(ctx context.Context, alias string) error {
	switch _, err := s.Store.Metadata(ctx, alias); {
	case errors.Is(err, ErrNotFound):
		return nil
	case err != nil:
		return err
	}
	s.saw(alias, nil)
	return ErrNameTaken
}

// Rename gives the account that summary describes the name alias and keeps the
// rest of it, under the save lock. It fails if the account was replaced since
// summary was read, or if the name is taken. The account is saved under the new
// name before it is removed under the old one, so that a failure in between
// leaves two and loses none. The TOTP steps given out under the old name are
// taken under the new one in queue.
func (s *Service) Rename(ctx context.Context, summary AccountSummary, alias string, queue *totp.Queue) (AccountSummary, error) {
	var none AccountSummary
	if err := ValidateNewAlias(alias); err != nil {
		return none, err
	}
	unlock, err := s.Store.Lock(ctx)
	if err != nil {
		return none, err
	}
	defer unlock()
	account, err := s.Reveal(ctx, summary)
	if err != nil {
		return none, err
	}
	account.Alias, account.SavedAt = alias, s.now()
	return s.move(ctx, summary, account, queue)
}

// move saves account, which summary describes under another name, under its own,
// and then removes that one. The caller holds the save lock.
func (s *Service) move(ctx context.Context, summary AccountSummary, account Account, queue *totp.Queue) (AccountSummary, error) {
	var none AccountSummary
	old, alias := summary.Alias, account.Alias
	if err := s.Free(ctx, alias); err != nil {
		return none, err
	}
	// Encoded again, not copied: a store may seal the name into the item.
	meta, sec, err := account.encode()
	if err != nil {
		return none, err
	}
	// The codes given out under the old name are those of the account as it was.
	if summary.TOTPPeriod > 0 {
		release, err := queue.Handover(old, alias, summary.TOTPPeriod)
		if err != nil {
			return none, err
		}
		defer release()
	}
	// What has been written is finished, whoever stops waiting.
	finish := context.WithoutCancel(ctx)
	if err := s.Store.Put(ctx, alias, meta, sec); err != nil {
		if _, ok := errors.AsType[notBegun](err); ok {
			return none, err
		}
		// A store can fail after it has written.
		switch _, read := s.Store.Metadata(finish, alias); {
		case read == nil:
			return none, bothNames(err, old, alias)
		case !errors.Is(read, ErrNotFound), MayBeWritten(err):
			// Nothing is to be removed on a guess.
			return none, Explain(fmt.Sprintf("the rename did not finish: the account still has the name %q, "+
				"and %q may exist beside it; see which the same store has before removing either", old, alias), err)
		}
		return none, err
	}
	if err := s.Store.Delete(finish, old); err != nil && !errors.Is(err, ErrNotFound) {
		// Or after it has removed.
		switch _, read := s.Store.Metadata(finish, old); {
		case read == nil:
			return none, bothNames(err, old, alias)
		case !errors.Is(read, ErrNotFound):
			return none, Explain(fmt.Sprintf("the account is saved as %q, which has all of it, and may still "+
				"be saved as %q too; if the same store has both, remove %q", alias, old, old), err)
		}
	}
	return decodeSummary(alias, meta)
}

// bothNames is the failure err of a rename that left the account under both
// names.
func bothNames(err error, old, alias string) error {
	return Explain(fmt.Sprintf(
		"the account is now saved as both %q and %q; %q has all of it, so remove %q from the same store",
		old, alias, alias, old), err)
}

// Explain puts message before err and keeps its code, where wrapping it would
// leave the message out of what a caller is told.
func Explain(message string, err error) error {
	return &UnfinishedRename{prefixed(message, err)}
}

// prefixed is Explain of a failure that is not a rename's.
func prefixed(message string, err error) error {
	coded, ok := errors.AsType[*acrederr.Error](err)
	if !ok {
		return fmt.Errorf("%s: %w", message, err)
	}
	return &acrederr.Error{Code: coded.Code, Message: message + ": " + coded.Error(), Details: coded.Details, Err: err}
}

// UnfinishedRename is a rename that may have left the account under both names,
// which its error says.
type UnfinishedRename struct{ Err error }

func (e *UnfinishedRename) Error() string { return e.Err.Error() }

func (e *UnfinishedRename) Unwrap() error { return e.Err }
