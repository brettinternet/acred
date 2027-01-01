// Making a password for a person in the extension, saving it, and filling it
// into the page that sets one. It is made here and reaches the browser only in
// the call that fills it.

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// The extension's requests to change a password, and to fill again one that was
// saved and not filled.
const (
	opChange = "change"
	opRefill = "refill"
)

// savedPassword says in a refusal that a new password was saved before it, with
// what the popup needs to fill it again or to put the old one back.
type savedPassword struct {
	Alias   string    `json:"alias"`
	SavedAt time.Time `json:"saved_at"`
	// ReplacedAt names the old password, of a change.
	ReplacedAt *time.Time `json:"replaced_at,omitempty"`
}

// passwordFill is one fill of a form that sets or changes a password.
type passwordFill struct {
	ops     recorded
	connect func(context.Context) (*extension.Client, error)
	tab     string
	change  bool
}

// run fills, with ready as fill.NewPassword.Ready.
func (p passwordFill) run(
	ctx context.Context, account vault.AccountSummary,
	ready func(context.Context, fill.Checked) (vault.AccountSummary, error),
) (fill.Result, error) {
	browser, err := opened(p.connect(ctx))
	if err != nil {
		return fill.Result{}, err
	}
	defer browser.Close()
	accounts, err := p.ops.deps.accounts()
	if err != nil {
		return fill.Result{}, err
	}
	filler := &fill.Filler{Browser: browser, Accounts: accounts, Queue: p.ops.deps.Queue}
	return filler.SetPassword(ctx, fill.NewPassword{
		TargetID: p.tab, Account: account, Change: p.change, Ready: ready,
	})
}

// record records a fill that was tried of an account that there is: the name
// typed for one that was not saved may be anything.
func (p passwordFill) record(ctx context.Context, alias string, result fill.Result, err error) {
	if err != nil || len(result.Filled) > 0 {
		p.ops.record(ctx, activity.Entry{
			Operation: "fill", Alias: alias, Origin: result.Origin,
			Fields: result.Filled, Result: resultOf(err),
		})
	}
}

// asks puts the question before a fill that no approval of a save stands for,
// where extension.fill asks for one, or because says why it is asked all the
// same.
func (p passwordFill) asks(
	ctx context.Context, account vault.AccountSummary, page fill.Checked, because string,
) error {
	if because == "" {
		if setting, _ := fillSetting(loadConfig()); setting != fillConfirm {
			return nil
		}
		because = fillAsks
	}
	if err := p.ops.deps.approveOwnFill(ctx, confirm.Change{
		Operation: confirm.Fill, Alias: account.Alias, Origins: []string{page.Origin},
		Previous: page.Previous,
	}, because); err != nil {
		return err
	}
	accounts, err := p.ops.deps.accounts()
	if err != nil {
		return err
	}
	now, err := accounts.Current(ctx, account.Alias)
	if err != nil {
		return err
	}
	return stillToFill(&account, now)
}

// saveAndFill saves through save, which is told the longest password to make,
// and fills what it saved. Once saved, a failure says so.
func (p passwordFill) saveAndFill(
	ctx context.Context, account vault.AccountSummary,
	save func(context.Context, operations, int) (accountView, error),
) (any, error) {
	var saved *savedPassword
	saveFirst := func(ctx context.Context, page fill.Checked) (vault.AccountSummary, error) {
		var none vault.AccountSummary
		// An approval of the save stands for the fill that follows it.
		approved := false
		noted := func(
			ask func(context.Context, confirm.Change) error,
		) func(context.Context, confirm.Change) error {
			if ask == nil {
				return nil
			}
			return func(ctx context.Context, change confirm.Change) error {
				err := ask(ctx, change)
				// The page may have left while the person was asked.
				if err == nil {
					err = page.StillThere(ctx)
				}
				// A question about agents' use alone is not one about the save.
				approved = approved || err == nil && change.Operation != confirm.SetWebsite
				return err
			}
		}
		ops := p.ops.operations
		ops.grant.approve, ops.grant.loosen = noted(ops.grant.approve), noted(ops.grant.loosen)
		// Under extension.save allow nothing asks.
		if ops.grant.approve == nil {
			if err := page.StillThere(ctx); err != nil {
				return none, err
			}
		}
		_, saveErr := save(ctx, ops, page.Length)
		// A save that failed although the account was written and is in use is a
		// save, of which the failure is told with what can be done.
		if saveErr != nil && !errors.Is(saveErr, vault.ErrSaved) {
			return none, saveErr
		}
		saved = &savedPassword{Alias: account.Alias}
		accounts, err := ops.deps.accounts()
		if err != nil {
			return none, err
		}
		summary, err := accounts.Lookup(ctx, account.Alias)
		if err != nil {
			return none, err
		}
		saved.SavedAt = summary.SavedAt
		if p.change {
			secret, err := accounts.Reveal(ctx, summary)
			if err != nil {
				return none, err
			}
			if len(secret.Previous) > 0 {
				saved.ReplacedAt = &secret.Previous[0].Replaced
			}
		}
		if saveErr != nil {
			return none, saveErr
		}
		// No page is named where nothing is to be filled.
		if !approved && page.Origin != "" {
			if err := p.asks(ctx, summary, page, ""); err != nil {
				return none, err
			}
		}
		return summary, nil
	}
	result, err := p.run(ctx, account, saveFirst)
	if p.change || saved != nil {
		p.record(ctx, account.Alias, result, err)
	}
	switch {
	case err != nil && saved != nil:
		return nil, afterSave(err, *saved)
	case err != nil:
		return nil, err
	}
	return savedAccount{Alias: saved.Alias, Origins: account.Origins, Filled: len(result.Filled) > 0}, nil
}

// afterSave is the refusal of a fill that followed a save.
func afterSave(err error, saved savedPassword) error {
	refusal := acrederr.Error{Code: "error", Message: err.Error(), Err: err}
	if coded, ok := errors.AsType[*acrederr.Error](err); ok {
		refusal = *coded
	}
	details := map[string]any{}
	maps.Copy(details, refusal.Details)
	details["saved"] = saved
	refusal.Message, refusal.Details = "the new password is saved, but "+refusal.Message, details
	return &refusal
}

// changeArgs is the arguments of a change and of a refill: the account as it was
// shown. Change says that a refill is of a change.
type changeArgs struct {
	Alias   string    `json:"alias"`
	SavedAt time.Time `json:"saved_at"`
	Change  bool      `json:"change"`
	Tab     string    `json:"tab"`
}

// viewedAccountToFill decodes the arguments of a change or a refill, and looks
// up the account, which has to be the one shown.
func viewedAccountToFill(
	ctx context.Context, ops recorded, args json.RawMessage,
) (changeArgs, vault.AccountSummary, error) {
	var in changeArgs
	var none vault.AccountSummary
	if err := decodeArgs(args, &in); err != nil {
		return in, none, err
	}
	if in.SavedAt.IsZero() || in.Tab == "" {
		return in, none, &usageError{msg: "a password is changed by the saved_at that was viewed, in a tab"}
	}
	accounts, err := ops.deps.accounts()
	if err != nil {
		return in, none, err
	}
	account, err := accounts.Lookup(ctx, in.Alias)
	if err == nil && !account.SavedAt.Equal(in.SavedAt) {
		err = vault.ErrChanged
	}
	return in, account, err
}

// changeFromExtension saves a new password for the account that was viewed, and
// fills it, with the old one, into the page that changes it.
func changeFromExtension(
	ctx context.Context, ops recorded, args json.RawMessage,
	connect func(context.Context) (*extension.Client, error),
) (any, error) {
	in, old, err := viewedAccountToFill(ctx, ops, args)
	if err != nil {
		return nil, err
	}
	if err := old.CheckFillable(); err != nil {
		return nil, err
	}
	accounts, err := ops.deps.accounts()
	if err != nil {
		return nil, err
	}
	secret, err := accounts.Reveal(ctx, old)
	if err != nil {
		return nil, err
	}
	// A new password would drop the command that prints one for good.
	if secret.Password == "" {
		return nil, notPermitted("this account has no stored password to change", nil)
	}
	p := passwordFill{ops, connect, in.Tab, true}
	return p.saveAndFill(ctx, old, func(ctx context.Context, o operations, length int) (accountView, error) {
		password, err := vault.GeneratePassword(length)
		if err != nil {
			return accountView{}, err
		}
		edit := vault.Edit{Account: vault.Account{
			Alias: old.Alias, Origins: old.Origins, Password: password, Match: old.Match,
			CreatedVia: editedVia(old),
		}}
		// All else stays, and a passkey does whatever is kept.
		for _, name := range old.Fields {
			if name != vault.FieldPassword && name != vault.FieldPasskey {
				edit.Keep = append(edit.Keep, name)
			}
		}
		return recorded{o}.edit(ctx, old.Alias, old.SavedAt, edit)
	})
}

// refillFromExtension fills again what a save did not get into the page.
func refillFromExtension(
	ctx context.Context, ops recorded, args json.RawMessage,
	connect func(context.Context) (*extension.Client, error),
) (any, error) {
	in, account, err := viewedAccountToFill(ctx, ops, args)
	if err != nil {
		return nil, err
	}
	accounts, err := ops.deps.accounts()
	if err != nil {
		return nil, err
	}
	stored, err := accounts.Reveal(ctx, account)
	if err != nil {
		return nil, err
	}
	// Nothing was saved of a password that a command prints.
	if stored.Password == "" {
		return nil, notPermitted("this account has no stored password to fill", nil)
	}
	// Nor is it asked about one before it, where there is none.
	if in.Change && len(stored.Previous) == 0 {
		return nil, &acrederr.Error{Code: acrederr.NoValue, Message: "this account has no previous password"}
	}
	// Under extension.save confirm it is asked about each time, as the next click
	// of any fill is: the request does not say that a save was approved, and what
	// it fills may hold a previous password.
	var because string
	if ops.grant.approve != nil {
		because = "extension.save is confirm"
	}
	p := passwordFill{ops, connect, in.Tab, in.Change}
	result, err := p.run(ctx, account, func(ctx context.Context, page fill.Checked) (vault.AccountSummary, error) {
		if page.Origin == "" {
			return account, nil
		}
		return account, p.asks(ctx, account, page, because)
	})
	p.record(ctx, account.Alias, result, err)
	if err != nil {
		// Still saved and not filled, so the offer stays.
		left := savedPassword{Alias: account.Alias, SavedAt: account.SavedAt}
		if in.Change {
			accounts, openErr := ops.deps.accounts()
			if openErr != nil {
				return nil, err
			}
			secret, revealErr := accounts.Reveal(ctx, account)
			if revealErr != nil || len(secret.Previous) == 0 {
				return nil, err
			}
			left.ReplacedAt = &secret.Previous[0].Replaced
		}
		return nil, afterSave(err, left)
	}
	if len(result.Filled) == 0 {
		return nil, &acrederr.Error{Code: acrederr.NoField, Message: "no form on this page sets a password"}
	}
	return savedAccount{Alias: account.Alias, Origins: account.Origins, Filled: true}, nil
}

// editedVia is how an account that the extension edits is recorded: only one
// made at the terminal may hold commands, so it stays one.
func editedVia(old vault.AccountSummary) string {
	if old.CreatedVia == vault.CreatedViaCLI {
		return vault.CreatedViaCLI
	}
	return vault.CreatedViaExtension
}

// newAccountFields are the names of the values that a new account will have, as
// far as a fill of a sign-up form goes by them.
func newAccountFields(username string) []string {
	if username == "" {
		return []string{vault.FieldPassword}
	}
	return []string{vault.FieldUsername, vault.FieldPassword}
}
