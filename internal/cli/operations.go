package cli

import (
	"context"

	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// grant is what one client may ask of the operations. The zero grant allows
// nothing.
type grant struct {
	list, fill, remove bool
	save               savePolicy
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
	if !o.grant.list {
		return nil, refuse("list")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return nil, err
	}
	summaries, err := accounts.List(ctx, pageURL)
	if err != nil {
		return nil, err
	}
	views := make([]accountView, len(summaries))
	for i, s := range summaries {
		views[i] = viewOf(s)
	}
	return views, nil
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
	browser, err := connect(ctx)
	if err != nil {
		return fill.Result{}, err
	}
	defer browser.Close()

	filler := &fill.Filler{Browser: browser, Accounts: accounts, Queue: o.deps.Queue}
	return filler.Fill(ctx, opts)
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
	saved, err := accounts.SaveIf(ctx, account, allowHTTP, policy.mayReplace())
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
	return accounts.Delete(ctx, alias)
}
