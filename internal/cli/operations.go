package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/vault"
)

// The clients, by the names that their grants have.
const (
	clientCLI       = "cli"
	clientTUI       = "tui"
	clientExtension = "extension"
	clientMCP       = "mcp"
)

// grant is what one client may ask of the operations. The zero grant allows
// nothing.
type grant struct {
	// name is what the record of activity calls the client.
	name                       string
	list, fill, remove, rename bool
	// accounts are the names of the accounts that listing, filling, and saving
	// reach: to such a client there are no others. None is all of them.
	accounts globs
	// backup permits writing every account, secrets and all, to a backup, and
	// restore comparing one with the store and writing it back.
	backup, restore bool
	// export permits writing every account to a file that is not encrypted.
	export bool
	// imports permits adding the logins of another manager's export, and taking
	// its password and TOTP secret into an account that has one.
	imports bool
	// addsOnly says that an import of this client takes a login that an account
	// has for one that is here, whatever its values, and so changes none.
	addsOnly bool
	// edit permits changing an account's setting for agents and the choice for one
	// of its sites, and, with save, editing it.
	edit bool
	// declined holds the origins that the person said agents may not use an
	// account on, which are not asked about again. Nil keeps none.
	declined *sync.Map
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
	// inBrowser is of the extension: a TOTP code takes that setting as well, and
	// no command is run for a username, which takes no approval.
	inBrowser bool
	// reread, if set, is asked after an approval to reveal, and before anything is
	// read: the setting may have been changed while the person was asked.
	reread func() error
	// shown, if set, refuses a save over an account that is not the one the
	// client was shown, or nil where it was shown that there is none.
	shown *shownAccount
	// oneQuestion says that an edit asks once for all it does: with loosen where
	// it lets more happen, which covers adding a site while keeping a secret, and
	// else with approve. A new account's websites for agents join approve's.
	oneQuestion bool
	// approve, if set, is asked before an account is saved, removed, or renamed,
	// and the change is made only if the account is then as approve was told. Under
	// revealConfirm it is also asked before reveal reads a secret. An edit that
	// adds a site while it keeps a secret is refused without it.
	approve func(context.Context, confirm.Change) error
	// loosen is asked before agents are let do more with an account that exists,
	// before a site is set to the website for agents, and before an account with a
	// command is saved. Nil refuses all three.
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
var terminalGrant = grant{
	name: clientCLI, list: true, fill: true, remove: true, rename: true, edit: true, backup: true, restore: true, imports: true, export: true, save: savePolicy{unrestricted: true},
}

// mcpGrant is the MCP server's: what --allow-save permits, and no removal.
func mcpGrant(policy savePolicy) grant {
	return grant{name: clientMCP, list: true, fill: true, save: policy, declined: &sync.Map{}}
}

// operations is what every client of acred calls: list, fill, save, remove,
// rename, edit, view, reveal, backup, restore, import, and export, each refused with not_permitted outside the client's
// grant.
type operations struct {
	deps  Dependencies
	grant grant
}

// refuse is the refusal of an operation the grant leaves out.
func refuse(operation string) error {
	return notPermitted("this client may not "+operation+" accounts", map[string]any{"operation": operation})
}

// list returns what may be shown of the accounts, filtered by pageURL if set,
// and what cannot be read.
func (o operations) list(ctx context.Context, pageURL string) ([]accountView, []vault.Unreadable, error) {
	listing, err := o.summaries(ctx, pageURL)
	if err != nil {
		return nil, nil, err
	}
	views := make([]accountView, len(listing.Accounts))
	for i, s := range listing.Accounts {
		views[i] = viewOf(s)
	}
	return views, listing.Unreadable, nil
}

// summaries is list, with all that a listing reads of each account.
func (o operations) summaries(ctx context.Context, pageURL string) (vault.Listing, error) {
	var none vault.Listing
	if !o.grant.list {
		return none, refuse("list")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return none, err
	}
	var page string
	if pageURL != "" {
		if page, err = origin.Normalize(pageURL); err != nil {
			return none, err
		}
	}
	listing, err := accounts.ListOf(ctx, "", o.grant.accounts.match)
	if err != nil || page == "" {
		return listing, err
	}
	listing.Accounts = vault.Fitting(listing.Accounts, page, o.grant.person)
	return listing, nil
}

// unnamed is err as an agent that named no account is told it. An account that
// cannot be read may be one it is not to be told of, so of the failure only the
// code is kept, with the command that shows a person which account it is.
func (o operations) unnamed(err error) error {
	if _, ok := errors.AsType[*vault.UnreadableError](err); !ok {
		return err
	}
	refusal := &acrederr.Error{Code: "error"}
	if coded, ok := errors.AsType[*acrederr.Error](err); ok {
		refusal.Code = coded.Code
	}
	list := "acred account list"
	if name := o.deps.store.Name; name != "" {
		// The person's shell may select another store.
		list += " --store " + name
	}
	refusal.Message = "an account or token cannot be read; the person can see which one with " + list +
		", run with the same store settings"
	return refusal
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
	opts.Reaches, opts.Reach = o.grant.accounts.match, o.deps.reach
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
	// What was approved, which covers the one further try of a person's fill and
	// the later pages of a sign-in on the same origin.
	var approved approval
	opts.Approve = func(ctx context.Context, account vault.AccountSummary, page, frame string) error {
		// A frame of another site than the page's is part of what is approved.
		on := page
		if frame == page {
			frame = ""
		} else if frame != "" {
			on += " " + frame
		}
		if approved.covers(account, on) {
			return nil
		}
		change := confirm.Change{Operation: confirm.SignIn, Alias: account.Alias, Origins: []string{page}, Frame: frame}
		if slices.Contains(opts.Only, fill.FieldNewPasskey) {
			change.Operation = confirm.AddPasskey
		}
		var err error
		switch {
		case !o.grant.person:
			err = o.deps.approveFill(ctx, change, slices.Contains(opts.Only, vault.FieldPasskey))
		default:
			change.Operation = confirm.Fill
			err = o.deps.approveOwnFill(ctx, change, fillAsks)
		}
		if err != nil {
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
		if err := stillToFill(&account, now); err != nil {
			return err
		}
		approved.add(account, on)
		return nil
	}
	// An agent is let onto another host of a website only by asking.
	if !o.grant.person && o.deps.unaskable() == nil {
		widen := o.widen(accounts, slices.Contains(opts.Only, fill.FieldNewPasskey))
		opts.Widen = func(ctx context.Context, account vault.AccountSummary, page string) (vault.AccountSummary, error) {
			widened, err := widen(ctx, account, page)
			if err == nil {
				// Its question stood for this origin's, and what was approved
				// before holds for the account that acred itself added it to.
				if unchanged(approved.account, &account) == nil {
					approved.account = &widened
				}
				approved.add(widened, page)
			}
			return widened, err
		}
	}
	browser, err := connect(ctx)
	if err != nil {
		return fill.Result{}, err
	}
	defer browser.Close()

	filler := &fill.Filler{Browser: browser, Accounts: accounts, Queue: o.deps.Queue}
	opts.Person = o.grant.person
	result, err := filler.Fill(ctx, opts)
	if !o.grant.person && opts.Alias == "" {
		err = o.unnamed(err)
	}
	if again, ok := retryFor(opts, err); ok && o.grant.person {
		return filler.Fill(ctx, again)
	}
	return result, err
}

// approval is what the person approved during one fill: one account, on the
// origins they were asked about by name.
type approval struct {
	account *vault.AccountSummary
	origins []string
}

func (a *approval) covers(account vault.AccountSummary, origin string) bool {
	return slices.Contains(a.origins, origin) && unchanged(a.account, &account) == nil
}

func (a *approval) add(account vault.AccountSummary, origin string) {
	if unchanged(a.account, &account) != nil {
		a.account, a.origins = &account, nil
	}
	a.origins = append(a.origins, origin)
}

// widen asks the person whether agents may use an account on another host of its
// website, and adds that site to it on a yes. addsPasskey says that the fill is
// to add a passkey there.
func (o operations) widen(accounts *vault.Service, addsPasskey bool) func(
	context.Context, vault.AccountSummary, string,
) (vault.AccountSummary, error) {
	return func(ctx context.Context, account vault.AccountSummary, page string) (vault.AccountSummary, error) {
		var none vault.AccountSummary
		refused := func(why string) (vault.AccountSummary, error) {
			return none, notPermitted(fmt.Sprintf("agents may not use account %q on this site: %s; nothing was filled",
				account.Alias, why), map[string]any{"alias": account.Alias, "origin": page})
		}
		if o.grant.declined != nil {
			if _, no := o.grant.declined.Load(page); no {
				return refused("the person said no, and is not asked about this site again")
			}
		}
		change := confirm.Change{
			Operation: confirm.AddSite, Alias: account.Alias, Origins: []string{page}, Passkey: addsPasskey,
		}
		if _, err := change.Text(); err != nil {
			return none, fill.ErrCannotAsk // it cannot be shown whole
		}
		switch err := o.deps.ask(ctx, change, agentAskTimeout); {
		case errors.Is(err, confirm.ErrUnavailable):
			return none, fill.ErrCannotAsk
		case errors.Is(err, errDeclined):
			if o.grant.declined != nil {
				o.grant.declined.Store(page, true)
			}
			return refused(err.Error())
		case errors.Is(err, errUnanswered):
			return refused(err.Error())
		case errors.Is(err, extension.ErrQuestionOpen):
			return refused("another question is waiting for the person; try again once it is answered")
		case err != nil:
			return refused("acred cannot ask the person: " + err.Error())
		}
		// The person approved, and what follows can outlast the call.
		late := func(err error) (vault.AccountSummary, error) {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return none, fill.OutOfTime(account)
			}
			return none, err
		}
		now, err := accounts.Current(ctx, account.Alias)
		if err != nil {
			return late(err)
		}
		if err := stillToFill(&account, now); err != nil {
			return none, err
		}
		// It fails if the account was replaced since that read.
		widened, err := accounts.AddSite(ctx, account, page)
		if err != nil {
			return late(err)
		}
		return widened, nil
	}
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
	return opts, false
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
	// Before anything is asked: no account comes about whose command could not be
	// approved again, as a restore of it would have to.
	if account.HasCommand() && o.grant.loosen != nil {
		whole, err := account.Validate(allowHTTP)
		if err != nil {
			return none, err
		}
		if !commandAskable(whole.Alias, whole.Origins, tokenNames(whole)) {
			return none, notPermitted("the name, sites, and tokens are too long to ask your approval of; "+
				"take a shorter name, or fewer sites or tokens", map[string]any{"alias": whole.Alias})
		}
	}
	mayReplace := policy.mayReplace()
	// The account that the person approved letting agents do more with.
	var loosened *vault.AccountSummary
	// The one they were asked about before a site was set to the website for
	// agents, if they were.
	var widened *shownAccount
	// Its websites for agents, where approve's question says them too.
	var websites []string
	check := func(old *vault.AccountSummary) error {
		if len(account.NewlyForAgents(old)) > 0 {
			if widened == nil {
				return notPermitted("the account changed while it was being saved; nothing was changed, so save it again", nil)
			}
			if err := unchanged(widened.account, old); err != nil {
				return err
			}
		}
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
			sites := vault.AgentSites(account.Origins, account.Inheriting(old).Match)
			if err := o.askForMore(ctx, account.Alias, sites, account.Agents); err != nil {
				return none, err
			}
			loosened = old
		}
	}
	if len(account.Match) > 0 {
		// What is asked about is what is written.
		if account, err = account.Validate(allowHTTP); err != nil {
			return none, err
		}
		old, err := accounts.Current(ctx, account.Alias)
		if err != nil {
			return none, err
		}
		if domains := account.NewlyForAgents(old); len(domains) > 0 {
			if o.grant.oneQuestion && o.grant.approve != nil {
				websites = domains
			} else if err := o.askForWebsites(ctx, account.Alias, domains); err != nil {
				return none, err
			}
			widened = &shownAccount{old}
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
		change := commandSave(account.Alias, account.Origins, tokenNames(account), asked != nil)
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
		change := confirm.Change{
			Operation: confirm.Save, Alias: account.Alias, Origins: account.Origins, Replaces: asked != nil,
			Websites: websites,
		}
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

// askForWebsites has the person approve letting agents use an account anywhere
// on the websites.
func (o operations) askForWebsites(ctx context.Context, alias string, domains []string) error {
	if o.grant.loosen == nil {
		return notPermitted("this client may not let agents do more with an account", map[string]any{"alias": alias})
	}
	return o.grant.loosen(ctx, confirm.Change{Operation: confirm.SetWebsite, Alias: alias, Origins: domains})
}

// setMatch changes the choice for one site of an account and nothing else of it.
func (o operations) setMatch(ctx context.Context, alias, site, match string) (accountView, error) {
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
	// The site is not repeated, since it may be a secret typed by mistake.
	if !slices.Contains(account.Origins, site) {
		return none, &usageError{msg: "--site names a site that the account has; see acred account list"}
	}
	if err := vault.CheckSiteMatch(site, match); err != nil {
		return none, &usageError{msg: err.Error()}
	}
	if account.Choice(site) == match {
		return viewOf(account), nil
	}
	if match == vault.MatchWebsiteAgents {
		// Refused before the person is asked, if a restore could no longer ask.
		next := map[string]string{site: match}
		for o, choice := range account.Match {
			if o != site {
				next[o] = choice
			}
		}
		if websiteAskable(account.Alias, account.Origins, account.Match) &&
			!websiteAskable(account.Alias, account.Origins, next) {
			return none, tooLong(account.Alias)
		}
		domain, _ := origin.Website(site)
		if err := o.askForWebsites(ctx, account.Alias, []string{domain}); err != nil {
			return none, err
		}
	}
	// It fails if the account was replaced while the person was asked.
	saved, err := accounts.SetMatch(ctx, account, site, match)
	if err != nil {
		return none, err
	}
	return viewOf(saved), nil
}

// setPage changes the page to open of an account and nothing else of it. It
// asks nothing, since it changes only where to go on the account's own sites.
func (o operations) setPage(ctx context.Context, alias, page string) (accountView, error) {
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
	if site, err := origin.Normalize(page); err != nil || !account.Matches(site) {
		return none, &usageError{msg: "--page is not on a site of the account; see acred account list"}
	}
	saved, err := accounts.SetPage(ctx, account, page)
	if err != nil {
		return none, err
	}
	return viewOf(saved), nil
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
		if err := o.askForMore(ctx, account.Alias, account.AgentSites(), agents); err != nil {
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
	if o.grant.dropPasskey && o.grant.approve == nil && o.grant.shown == nil {
		return accounts.Delete(ctx, alias)
	}
	keeps := func(old vault.AccountSummary) error {
		if old.Passkey != nil && !o.grant.dropPasskey {
			return notPermitted("the account has a passkey, which removing it would lose; "+
				"remove it at the terminal with acred account rm", map[string]any{"alias": old.Alias})
		}
		return nil
	}
	if shown := o.grant.shown; shown != nil {
		rest := keeps
		keeps = func(old vault.AccountSummary) error {
			if unchanged(shown.account, &old) != nil {
				return vault.ErrChanged
			}
			return rest(old)
		}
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
		return none, &usageError{msg: vault.NameRule}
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
	// A command is approved with the name, which has to leave room for the
	// question. Only the secret says whether there is one.
	whole, err := accounts.Reveal(ctx, account)
	if err != nil {
		return none, err
	}
	// Where no name would fit, the rename makes nothing worse, and a backup says
	// what else to do.
	if whole.HasCommand() && !commandAskable(newAlias, whole.Origins, tokenNames(whole)) &&
		commandAskable("a", whole.Origins, tokenNames(whole)) {
		return none, notPermitted("this account runs a command, and the question to approve it would not fit "+
			"with that name; take a shorter name", map[string]any{"alias": account.Alias})
	}
	// Nor is a backup made of an account whose websites a restore could not ask about.
	if !websiteAskable(newAlias, account.Origins, account.Match) &&
		websiteAskable("a", account.Origins, account.Match) {
		return none, notPermitted("agents use this account on whole websites, and the question to approve that "+
			"would not fit with that name; take a shorter name", map[string]any{"alias": account.Alias})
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

// stillToFill is unchanged for a fill, which changes nothing.
func stillToFill(asked, now *vault.AccountSummary) error {
	if unchanged(asked, now) != nil {
		return notPermitted("the account changed while you were asked; nothing was filled, so ask again", nil)
	}
	return nil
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

// commandSave is the question to save an account with a command.
func commandSave(alias string, origins, tokens []string, replaces bool) confirm.Change {
	return confirm.Change{
		Operation: confirm.Save, Alias: alias, Origins: origins, Replaces: replaces, Command: true, Tokens: tokens,
	}
}

// commandAskable reports whether that question can be shown whole, in the longest
// form that an account may need: that of a replacement.
func commandAskable(alias string, origins, tokens []string) bool {
	_, err := commandSave(alias, origins, tokens, true).Text()
	return err == nil
}

// tokenNames are the names of the tokens that a's commands get, each once.
func tokenNames(a vault.Account) []string {
	return slices.Compact(slices.Sorted(maps.Values(a.Tokens)))
}
