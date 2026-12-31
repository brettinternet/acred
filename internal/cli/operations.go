package cli

import (
	"context"
	"errors"
	"slices"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// grant is what one client may ask of the operations. The zero grant allows
// nothing.
type grant struct {
	list, fill, remove bool
	// person says that the client is a person, who sees the page, and not an
	// agent: the popup, the shortcut, the right-click menu, and the terminal UI
	// are, and acred fill is not.
	person bool
	save   savePolicy
	// dropPasskey permits a save or removal that loses an account's passkey.
	// Only the terminal sets it, for a person who was told or passed --yes.
	dropPasskey bool
	// approve, if set, is asked before an account is saved or removed, and the
	// change is made only if the account is then as approve was told.
	approve func(context.Context, confirm.Change) error
}

// The terminal is the person at their own shell.
var terminalGrant = grant{list: true, fill: true, remove: true, save: savePolicy{unrestricted: true}}

// mcpGrant is the MCP server's: what --allow-save permits, and no removal.
func mcpGrant(policy savePolicy) grant { return grant{list: true, fill: true, save: policy} }

// operations is what every client of acred calls: list, fill, save, and remove,
// each refused with not_permitted outside the client's grant.
type operations struct {
	deps  Dependencies
	grant grant
}

// refuse is the refusal of an operation the grant leaves out.
func refuse(operation string) error {
	return notPermitted("this client may not "+operation+" accounts", map[string]any{"operation": operation})
}

// list returns what may be shown of the accounts, filtered by pageURL if set.
func (o operations) list(ctx context.Context, pageURL string) ([]accountView, error) {
	summaries, err := o.summaries(ctx, pageURL)
	if err != nil {
		return nil, err
	}
	views := make([]accountView, len(summaries))
	for i, s := range summaries {
		views[i] = viewOf(s)
	}
	return views, nil
}

// summaries is list, with all that a listing reads of each account.
func (o operations) summaries(ctx context.Context, pageURL string) ([]vault.AccountSummary, error) {
	if !o.grant.list {
		return nil, refuse("list")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return nil, err
	}
	return accounts.List(ctx, pageURL)
}

// fill opens the store and, through connect, the browser for one fill, and
// closes the browser after.
func (o operations) fill(
	ctx context.Context, connect func(context.Context) (Browser, error), opts fill.Options,
) (fill.Result, error) {
	if !o.grant.fill {
		return fill.Result{}, refuse("fill")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return fill.Result{}, err
	}
	// A wrong alias is reported as such with no browser running.
	if opts.Alias != "" {
		if _, err := accounts.Lookup(ctx, opts.Alias); err != nil {
			return fill.Result{}, err
		}
	}
	if slices.Contains(opts.Only, fill.FieldNewPasskey) {
		// A registration changes an account, so it takes what a save does.
		if !o.grant.save.permitted() {
			return fill.Result{}, refuse("save")
		}
		opts.Authorize = o.grant.save.mayChange
	}
	browser, err := connect(ctx)
	if err != nil {
		return fill.Result{}, err
	}
	defer browser.Close()

	filler := &fill.Filler{Browser: browser, Accounts: accounts, Queue: o.deps.Queue}
	opts.Person = o.grant.person
	result, err := filler.Fill(ctx, opts)
	if again, ok := retryFor(opts, err); ok && o.grant.person {
		return filler.Fill(ctx, again)
	}
	return result, err
}

// retryFor is the fill to try once for a person after a refusal that an agent
// would answer by calling again, and false for any other error.
func retryFor(opts fill.Options, err error) (fill.Options, bool) {
	refused, ok := errors.AsType[*acrederr.Error](err)
	if !ok {
		return opts, false
	}
	// A person who listed fields gets those or the refusal, never others.
	if retry, ok := refused.Details["retry"].(*fill.Retry); ok && len(opts.Only) == 0 {
		opts.Only, opts.Submit = retry.Only, &retry.Submit
		return opts, true
	}
	// The person can press what acred cannot choose.
	opts.Submit = new(bool)
	return opts, refused.Code == acrederr.NoSubmitControl
}

// save creates or replaces a whole account, if the grant allows its alias, all
// its origins, and the replacement.
func (o operations) save(ctx context.Context, account vault.Account, allowHTTP bool) (accountView, error) {
	var none accountView
	policy := o.grant.save
	if !policy.permitted() {
		return none, refuse("save")
	}
	if err := policy.mayUseAlias(account.Alias); err != nil {
		return none, err
	}
	if !policy.unrestricted {
		rules, _, err := parseAccountOrigins(account.Origins, allowHTTP)
		if err != nil {
			return none, &usageError{msg: "an origin is not an account origin"}
		}
		if err := policy.mayUseOrigins(rules); err != nil {
			return none, err
		}
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return none, err
	}
	mayReplace := policy.mayReplace()
	check := func(old *vault.AccountSummary) error {
		if old != nil && old.Passkey != nil && !o.grant.dropPasskey {
			return notPermitted("the account has a passkey, which saving it again would lose; "+
				"replace it at the terminal with acred account add", map[string]any{"alias": old.Alias})
		}
		if mayReplace != nil {
			return mayReplace(old)
		}
		return nil
	}
	if o.grant.approve != nil {
		// What is asked about is what is written.
		if account, err = account.Validate(allowHTTP); err != nil {
			return none, err
		}
		asked, err := accounts.Current(ctx, account.Alias)
		if err != nil {
			return none, err
		}
		// Refused before the person is asked about it.
		if err := check(asked); err != nil {
			return none, err
		}
		change := confirm.Change{Operation: confirm.Save, Alias: account.Alias, Origins: account.Origins, Replaces: asked != nil}
		if err := o.grant.approve(ctx, change); err != nil {
			return none, err
		}
		check = func(now *vault.AccountSummary) error { return unchanged(asked, now) }
	}
	saved, err := accounts.SaveIf(ctx, account, allowHTTP, check)
	if err != nil {
		return none, err
	}
	return viewOf(saved), nil
}

// remove deletes an account.
func (o operations) remove(ctx context.Context, alias string) error {
	if !o.grant.remove {
		return refuse("remove")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return err
	}
	if o.grant.dropPasskey && o.grant.approve == nil {
		return accounts.Delete(ctx, alias)
	}
	keeps := func(old vault.AccountSummary) error {
		if old.Passkey != nil && !o.grant.dropPasskey {
			return notPermitted("the account has a passkey, which removing it would lose; "+
				"remove it at the terminal with acred account rm", map[string]any{"alias": old.Alias})
		}
		return nil
	}
	if o.grant.approve == nil {
		return accounts.DeleteIf(ctx, alias, keeps)
	}
	asked, err := accounts.Lookup(ctx, alias)
	if err != nil {
		return err
	}
	// Refused before the person is asked about it.
	if err := keeps(asked); err != nil {
		return err
	}
	change := confirm.Change{Operation: confirm.Remove, Alias: asked.Alias, Origins: asked.Origins}
	if err := o.grant.approve(ctx, change); err != nil {
		return err
	}
	return accounts.DeleteIf(ctx, alias, func(now vault.AccountSummary) error { return unchanged(&asked, &now) })
}

// unchanged refuses a change of an account that is no longer as the person was
// told: absent, or the one saved then.
func unchanged(asked, now *vault.AccountSummary) error {
	if asked == nil && now == nil ||
		asked != nil && now != nil && asked.SavedAt.Equal(now.SavedAt) && slices.Equal(asked.Origins, now.Origins) {
		return nil
	}
	return notPermitted("the account changed while you were asked; nothing was changed, so ask again", nil)
}
