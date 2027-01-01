package cli

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// grant is what one client may ask of the operations. The zero grant allows
// nothing.
type grant struct {
	list, fill, remove, rename bool
	// accounts are the names of the accounts that listing, filling, and saving
	// reach: to such a client there are no others. None is all of them.
	accounts globs
	// edit permits changing an account's setting for agents.
	edit bool
	// person says that the client is a person, who sees the page, and not an
	// agent: the popup, the shortcut, the right-click menu, and the terminal UI
	// are, and acred fill is not.
	person bool
	save   savePolicy
	// dropPasskey permits a save or removal that loses an account's passkey.
	// Only the terminal sets it, for a person who was told or passed --yes.
	dropPasskey bool
	// view and reveal are of one account's values, for a person.
	view, reveal bool
	// secrets is what the setting named secretsSetting says reveal takes for a
	// password or secret field: revealConfirm or revealAllow, and anything
	// else, as the zero value, denies it.
	secrets, secretsSetting string
	// shown, if set, refuses a save over an account that is not the one the
	// client was shown, or nil where it was shown that there is none.
	shown *shownAccount
	// approve, if set, is asked before an account is saved, removed, or renamed,
	// and the change is made only if the account is then as approve was told. Under
	// revealConfirm it is also asked before reveal reads a secret.
	approve func(context.Context, confirm.Change) error
	// loosen is asked before agents are let do more with an account that exists,
	// and before an account with a command is saved. Nil refuses both.
	loosen func(context.Context, confirm.Change) error
}

// mayName refuses to save an account of a name outside those the client reaches.
// It goes by the name alone, so it does not say whether there is such an account.
func (g grant) mayName(alias string) error {
	if !g.accounts.match(alias) {
		return notPermitted("the alias matches no --account glob", map[string]any{"alias": alias})
	}
	return nil
}

// shownAccount is what a client was shown of the account it then saves.
type shownAccount struct{ account *vault.AccountSummary }

// The terminal is the person at their own shell.
var terminalGrant = grant{list: true, fill: true, remove: true, rename: true, edit: true, save: savePolicy{unrestricted: true}}

// mcpGrant is the MCP server's: what --allow-save permits, and no removal.
func mcpGrant(policy savePolicy) grant { return grant{list: true, fill: true, save: policy} }

// operations is what every client of acred calls: list, fill, save, remove,
// rename, edit, view, and reveal, each refused with not_permitted outside the client's
// grant.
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
	return accounts.ListOf(ctx, pageURL, o.grant.accounts.match)
}

// fill opens the store and, through connect, the browser for one fill, and
// closes the browser after.
func (o operations) fill(
	ctx context.Context, connect func(context.Context) (Browser, error), opts fill.Options,
) (fill.Result, error) {
	if !o.grant.fill {
		return fill.Result{}, refuse("fill")
	}
	if !o.grant.person {
		opts.Deadline = time.Now().Add(agentDeadline)
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return fill.Result{}, err
	}
	opts.Reaches = o.grant.accounts.match
	// A wrong alias is reported as such with no browser running. One the client
	// does not reach is not looked up: the filler refuses it.
	if opts.Alias != "" && o.grant.accounts.match(opts.Alias) {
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
	opts.Approve = func(ctx context.Context, account vault.AccountSummary, page string) error {
		change := confirm.Change{Operation: confirm.SignIn, Alias: account.Alias, Origins: []string{page}}
		if slices.Contains(opts.Only, fill.FieldNewPasskey) {
			change.Operation = confirm.AddPasskey
		}
		if err := o.deps.approveFill(ctx, change, slices.Contains(opts.Only, vault.FieldPasskey)); err != nil {
			return err
		}
		now, err := accounts.Current(ctx, account.Alias)
		if err != nil {
			// The person approved, and this read outlasted the call.
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return fill.OutOfTime(account)
			}
			return err
		}
		return unchanged(&account, now)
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
	if err := o.grant.mayName(account.Alias); err != nil {
		return none, err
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
	// The account that the person approved letting agents do more with.
	var loosened *vault.AccountSummary
	check := func(old *vault.AccountSummary) error {
		if o.grant.shown != nil {
			if err := unchanged(o.grant.shown.account, old); err != nil {
				return err
			}
		}
		// Whatever --allow-overwrite says.
		if !policy.unrestricted && old != nil && old.Agents != vault.AgentsAllow {
			return notPermitted("the person has limited what agents do with this account, so no agent may replace it",
				map[string]any{"alias": old.Alias})
		}
		if old != nil && account.Agents != "" && vault.LetsAgentsDoMore(old.Agents, account.Agents) {
			if err := unchanged(loosened, old); err != nil {
				return err
			}
		}
		if old != nil && old.Passkey != nil && !o.grant.dropPasskey {
			return notPermitted("the account has a passkey, which saving it again would lose; "+
				"replace it at the terminal with acred account add", map[string]any{"alias": old.Alias})
		}
		if mayReplace != nil {
			return mayReplace(old)
		}
		return nil
	}
	if account.Agents != "" {
		old, err := accounts.Current(ctx, account.Alias)
		if err != nil {
			return none, err
		}
		if old != nil && vault.LetsAgentsDoMore(old.Agents, account.Agents) {
			// What is asked about is what is written.
			if account, err = account.Validate(allowHTTP); err != nil {
				return none, err
			}
			if err := o.askForMore(ctx, account.Alias, account.Origins, account.Agents); err != nil {
				return none, err
			}
			loosened = old
		}
	}
	// A command can hand over whatever it reaches, so the person approves it.
	if account.HasCommand() {
		if o.grant.loosen == nil {
			return none, notPermitted("this client may not save an account with a command", map[string]any{"alias": account.Alias})
		}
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
		change := confirm.Change{
			Operation: confirm.Save, Alias: account.Alias, Origins: account.Origins, Replaces: asked != nil,
			Command: true, Tokens: slices.Compact(slices.Sorted(maps.Values(account.Tokens))),
		}
		if err := o.grant.loosen(ctx, change); err != nil {
			return none, err
		}
		rest := check
		check = func(now *vault.AccountSummary) error {
			if err := unchanged(asked, now); err != nil {
				return err
			}
			return rest(now)
		}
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

// askForMore has the person approve letting agents do more with an account.
func (o operations) askForMore(ctx context.Context, alias string, origins []string, agents string) error {
	if o.grant.loosen == nil {
		return notPermitted("this client may not let agents do more with an account", map[string]any{"alias": alias})
	}
	return o.grant.loosen(ctx, confirm.Change{Operation: confirm.SetAgents, Alias: alias, Origins: origins, Agents: agents})
}

// setAgents changes an account's setting for agents and nothing else of it.
func (o operations) setAgents(ctx context.Context, alias, agents string) (accountView, error) {
	var none accountView
	if !o.grant.edit {
		return none, refuse("edit")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return none, err
	}
	account, err := accounts.Lookup(ctx, alias)
	if err != nil {
		return none, err
	}
	if account.Agents == agents {
		return viewOf(account), nil
	}
	if vault.LetsAgentsDoMore(account.Agents, agents) {
		if err := o.askForMore(ctx, account.Alias, account.Origins, agents); err != nil {
			return none, err
		}
	}
	// It fails if the account was replaced while the person was asked.
	saved, err := accounts.SetAgents(ctx, account, agents)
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

// rename gives an account another name and keeps the rest of it. savedAt is
// that of the account the client was shown.
func (o operations) rename(ctx context.Context, alias, newAlias string, savedAt time.Time) (accountView, error) {
	var none accountView
	if !o.grant.rename {
		return none, refuse("rename")
	}
	if vault.ValidateNewAlias(newAlias) != nil {
		return none, &usageError{msg: aliasRules}
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return none, err
	}
	account, err := accounts.Lookup(ctx, alias)
	if err != nil {
		return none, err
	}
	if !account.SavedAt.Equal(savedAt) {
		return none, notPermitted("the account changed since it was shown; nothing was renamed", nil)
	}
	if newAlias == account.Alias {
		return viewOf(account), nil
	}
	if o.grant.approve != nil {
		// Refused before the person is asked about it.
		if err := accounts.Free(ctx, newAlias); err != nil {
			return none, err
		}
		change := confirm.Change{Operation: confirm.Rename, Alias: account.Alias, NewAlias: newAlias, Origins: account.Origins}
		if err := o.grant.approve(ctx, change); err != nil {
			return none, err
		}
	}
	// It fails if the account was replaced, or the name taken, meanwhile.
	renamed, err := accounts.Rename(ctx, account, newAlias, o.deps.Queue)
	if err != nil {
		return none, err
	}
	return viewOf(renamed), nil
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
