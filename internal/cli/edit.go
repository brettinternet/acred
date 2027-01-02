package cli

import (
	"bytes"
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/vault"
)

// edit saves a whole account as a client that shows one has it. With no alias it
// adds one, and a name that is taken is vault.ErrNameTaken. Else it saves over
// the account of alias that was saved at replaces, keeping what the edit names,
// and any other is vault.ErrChanged.
//
// No edit takes an account whose approval a restore could ask to one that it
// could not: that is an *unaskableEdit. What lets agents do more, and a new
// command, is approved as for any save. A site added while a stored secret is
// kept is in the change that approve is given, and is refused without one.
func (o operations) edit(ctx context.Context, alias string, replaces time.Time, edit vault.Edit) (accountView, error) {
	var none accountView
	if !o.grant.edit || !o.grant.save.permitted() {
		return none, refuse("edit")
	}
	// Once, for the question and for the write.
	edit, err := edit.Normalized()
	if err != nil {
		return none, err
	}
	name := edit.Account.Alias
	if err := o.grant.mayName(name); err != nil {
		return none, err
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return none, err
	}
	if alias == "" {
		if err := accounts.Free(ctx, name); err != nil {
			return none, err
		}
		// Nor one that takes the name while a question is open.
		o.grant.shown = &shownAccount{}
		return o.save(ctx, edit.Account, edit.AllowHTTP)
	}
	if err := o.grant.mayName(alias); err != nil {
		return none, err
	}
	summary, err := accounts.Lookup(ctx, alias)
	if acrederr.IsCode(err, acrederr.UnknownAccount) {
		return none, vault.ErrChanged
	}
	if err != nil {
		return none, err
	}
	if !summary.SavedAt.Equal(replaces) {
		return none, vault.ErrChanged
	}
	change := confirm.Change{Operation: confirm.Save, Alias: alias, Replaces: true}
	if name != alias {
		if !o.grant.rename {
			return none, refuse("rename")
		}
		if err := accounts.Free(ctx, name); err != nil {
			return none, err
		}
		change.NewAlias = name
	}
	old, err := accounts.Reveal(ctx, summary)
	if err != nil {
		return none, err
	}
	if !edit.Restore.IsZero() && old.PasswordCommand != "" {
		return none, notPermitted("the account gets its password from a command, which using a previous one "+
			"would drop for good; to replace the command, copy that password and save the account again with "+
			vault.AccountCommand("acred account add", alias, accounts.Reach), map[string]any{"alias": alias})
	}
	// Checked, and refused, before the person is asked about it.
	account, err := edit.Apply(old)
	if err != nil {
		return none, err
	}
	change.Origins = account.Origins
	var added []string // sites that the account does not have
	for _, site := range account.Origins {
		if !slices.Contains(summary.Origins, site) {
			added = append(added, site)
		}
	}
	command := change
	command.Command, command.Tokens = true, tokenNames(account)
	newCommand := hasNewCommand(old, account)
	if err := askableEdit(old, account, added, command, newCommand); err != nil {
		return none, err
	}

	more := vault.LetsAgentsDoMore(summary.Agents, account.Agents)
	websites := account.NewlyForAgents(&summary)
	if keepsSecret(summary, edit.Keep) {
		change.Added = added
	}
	// A password put back is filled on sites it was not saved for, so the
	// question names those.
	if previous, ok := old.PreviousAt(edit.Restore); ok {
		change.Restored, change.Added = true, nil
		for _, site := range account.Origins {
			if !slices.Contains(previous.Origins, site) {
				change.Added = append(change.Added, site)
			}
		}
	}
	if o.grant.oneQuestion {
		question := editQuestion(old, account, change)
		question.Websites = websites
		// Agents that may do more may do it on every website the account already
		// has for them.
		if more {
			question.Websites = account.Inheriting(&summary).NewlyForAgents(nil)
		}
		if newCommand {
			question.Command, question.Tokens = true, command.Tokens
		}
		ask := o.grant.approve
		if len(question.Added) > 0 || more || len(websites) > 0 || newCommand {
			if ask = o.grant.loosen; ask == nil {
				return none, notPermitted("this client may not let more happen with an account", map[string]any{"alias": alias})
			}
		}
		if ask != nil {
			if err := ask(ctx, question); err != nil {
				return none, err
			}
		}
		return o.write(ctx, accounts, summary, edit)
	}
	if more {
		if err := o.askForMore(ctx, alias, vault.AgentSites(account.Origins, account.Match), account.Agents); err != nil {
			return none, err
		}
	}
	if len(websites) > 0 {
		if err := o.askForWebsites(ctx, alias, websites); err != nil {
			return none, err
		}
	}
	// A command can hand over whatever it reaches, so the person approves a new
	// one.
	if newCommand {
		if o.grant.loosen == nil {
			return none, notPermitted("this client may not save an account with a command", map[string]any{"alias": alias})
		}
		if err := o.grant.loosen(ctx, command); err != nil {
			return none, err
		}
	}
	switch {
	case o.grant.approve != nil:
		if err := o.grant.approve(ctx, change); err != nil {
			return none, err
		}
	case len(change.Added) > 0:
		return none, notPermitted("adding a site to an account while keeping its secrets takes your approval; "+
			"nothing was changed", map[string]any{"alias": alias})
	}
	return o.write(ctx, accounts, summary, edit)
}

// useAgain makes the previous password that was replaced at that time the
// password of the account of alias again, as an edit that keeps everything else.
// savedAt is that of the account the client was shown.
func (o recorded) useAgain(ctx context.Context, alias string, savedAt, replaced time.Time) (accountView, error) {
	var none accountView
	accounts, err := o.deps.accounts()
	if err != nil {
		return none, err
	}
	summary, err := accounts.Lookup(ctx, alias)
	if acrederr.IsCode(err, acrederr.UnknownAccount) {
		return none, vault.ErrChanged
	}
	if err != nil {
		return none, err
	}
	account := vault.Account{Alias: summary.Alias, Origins: summary.Origins, CreatedVia: vault.CreatedViaCLI}
	// Only an account made at the terminal may hold commands, so it stays one.
	if o.grant.name == clientExtension && summary.CreatedVia != vault.CreatedViaCLI {
		account.CreatedVia = vault.CreatedViaExtension
	}
	edit := vault.Edit{Account: account, Restore: replaced}
	for _, name := range summary.Fields {
		// An edit keeps a passkey whatever it is told.
		if name != vault.FieldPassword && name != vault.FieldPasskey {
			edit.Keep = append(edit.Keep, name)
		}
	}
	return o.edit(ctx, alias, savedAt, edit)
}

// write applies an edit that has what approval it takes. It fails if the account
// was replaced, or the name taken, meanwhile.
func (o operations) write(
	ctx context.Context, accounts *vault.Service, summary vault.AccountSummary, edit vault.Edit,
) (accountView, error) {
	saved, err := accounts.Edit(ctx, summary, edit, o.deps.Queue)
	if err != nil {
		return accountView{}, err
	}
	return viewOf(saved), nil
}

// editQuestion is the one question about an edit of old into account: what
// change says, and the values and sites that differ, by name and never by value.
func editQuestion(old, account vault.Account, change confirm.Change) confirm.Change {
	change.Operation, change.Replaces = confirm.Edit, false
	compare := func(name string, had, has, same bool) {
		switch {
		case had && has && !same:
			change.Changed = append(change.Changed, name)
		case has && !had:
			change.Given = append(change.Given, name)
		case had && !has:
			change.Removed = append(change.Removed, name)
		}
	}
	for _, v := range []struct{ name, was, wasCommand, is, isCommand string }{
		{vault.FieldUsername, old.Username, old.UsernameCommand, account.Username, account.UsernameCommand},
		{vault.FieldPassword, old.Password, old.PasswordCommand, account.Password, account.PasswordCommand},
	} {
		compare(v.name, v.was+v.wasCommand != "", v.is+v.isCommand != "", v.was == v.is && v.wasCommand == v.isCommand)
	}
	sameTOTP := old.TOTPCommand == account.TOTPCommand
	if a, b := old.TOTP, account.TOTP; a != nil && b != nil {
		sameTOTP = sameTOTP && bytes.Equal(a.Secret(), b.Secret()) && a.Algorithm() == b.Algorithm() &&
			a.Digits() == b.Digits() && a.Period() == b.Period()
	}
	compare(vault.FieldTOTP, old.TOTP != nil || old.TOTPCommand != "",
		account.TOTP != nil || account.TOTPCommand != "", sameTOTP)
	field := func(a vault.Account, name string) (value string, secret, ok bool) {
		if value, ok = a.SecretValues[name]; ok {
			return value, true, true
		}
		value, ok = a.Values[name]
		return value, false, ok
	}
	names := slices.Concat(
		slices.Collect(maps.Keys(old.Values)), slices.Collect(maps.Keys(old.SecretValues)),
		slices.Collect(maps.Keys(account.Values)), slices.Collect(maps.Keys(account.SecretValues)),
	)
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		was, wasSecret, had := field(old, name)
		is, isSecret, has := field(account, name)
		exposed := had && has && wasSecret && !isSecret
		if exposed {
			change.Exposed = append(change.Exposed, name)
		}
		compare(name, had, has, was == is && (wasSecret == isSecret || exposed))
	}
	for _, site := range account.Origins {
		if !slices.Contains(old.Origins, site) && !slices.Contains(change.Added, site) {
			change.Sites = append(change.Sites, site)
		}
	}
	for _, site := range old.Origins {
		if !slices.Contains(account.Origins, site) {
			change.Dropped = append(change.Dropped, site)
		}
	}
	if account.Agents != old.Agents {
		change.Agents = account.Agents
	}
	choice := func(a vault.Account, site string) string { return cmp.Or(a.Match[site], vault.MatchWebsite) }
	for _, site := range account.Origins {
		was, is := choice(old, site), choice(account, site)
		if !slices.Contains(old.Origins, site) || was == is {
			continue
		}
		// Newly for agents is said by its website.
		switch is {
		case vault.MatchHost:
			change.ToHost = append(change.ToHost, site)
		case vault.MatchWebsite:
			change.ToWebsite = append(change.ToWebsite, site)
		}
	}
	change.Page = account.Page != old.Page
	change.Fixed = old.Passkey != nil || old.HasCommand()
	return change
}

// unaskableEdit is an edit that would leave an account whose command, or agents'
// use of it on its websites, could not be approved at a restore, which a backup
// therefore refuses. Site is the site that was added, or newly set to
// website-agents, where the refusal belongs, and empty for the name.
type unaskableEdit struct {
	Site string
	error
}

func (e *unaskableEdit) Unwrap() error { return e.error }

// askableEdit refuses an edit of old into account that a restore could not ask
// about. An account that is past the limit already is still saved, unless the
// edit renames it, adds a site, or gives it a new command, whose question is
// command.
func askableEdit(old, account vault.Account, added []string, command confirm.Change, newCommand bool) error {
	fits := func(a vault.Account, name string) bool {
		return (!a.HasCommand() || commandAskable(name, a.Origins, tokenNames(a))) &&
			websiteAskable(name, a.Origins, a.Match)
	}
	renamed := account.Alias != old.Alias
	if !renamed && len(added) == 0 && !newCommand && !fits(old, old.Alias) {
		return nil
	}
	// The question about a new command also names the name the account had.
	var asked error
	if newCommand {
		_, asked = command.Text()
	}
	if asked == nil && fits(account, account.Alias) {
		return nil
	}
	refused := &unaskableEdit{error: tooLong(old.Alias)}
	// With the name it had, it would fit: the name is what to change.
	if renamed && fits(account, old.Alias) {
		return refused
	}
	if len(added) > 0 {
		refused.Site = added[len(added)-1]
	}
	for _, site := range account.Origins {
		if slices.Contains(old.Origins, site) && account.Match[site] == vault.MatchWebsiteAgents &&
			old.Match[site] != vault.MatchWebsiteAgents {
			refused.Site = site
		}
	}
	return refused
}

// tooLong refuses a change after which a restore could not ask about the account.
func tooLong(alias string) error {
	return notPermitted("too long to ask your approval of; take a shorter name, or fewer sites, tokens, "+
		"or agent websites", map[string]any{"alias": alias})
}

// keepsSecret reports whether the account keeps anything secret through an edit
// that keeps these values. A passkey is always kept.
func keepsSecret(account vault.AccountSummary, keep []string) bool {
	return account.Passkey != nil || slices.ContainsFunc(keep, func(name string) bool {
		return name == vault.FieldPassword || name == vault.FieldTOTP || slices.Contains(account.SecretFields, name) ||
			name == vault.FieldUsername && account.UsernameFromCommand
	})
}

// hasNewCommand reports whether account runs a command that old did not.
func hasNewCommand(old, account vault.Account) bool {
	for _, command := range [][2]string{
		{old.UsernameCommand, account.UsernameCommand},
		{old.PasswordCommand, account.PasswordCommand},
		{old.TOTPCommand, account.TOTPCommand},
	} {
		if command[1] != "" && command[1] != command[0] {
			return true
		}
	}
	return false
}
