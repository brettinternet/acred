package cli

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/tui"
	"github.com/brettinternet/acred/internal/vault"
)

func (c tuiClient) Writable(ctx context.Context) error {
	accounts, err := c.deps.accounts()
	if err == nil {
		err = accounts.CheckKey()
	}
	if err != nil {
		return drawable(err)
	}
	return ctx.Err()
}

// Site is siteOrigin, with the form's words for the refusals that name a flag.
func (c tuiClient) Site(input string, allowHTTP bool) (string, error) {
	site, err := siteOrigin(input, allowHTTP)
	switch {
	case errors.Is(err, errSiteHTTP):
		return "", tui.ErrSiteHTTP
	case errors.Is(err, errSiteSeveral):
		return "", errors.New("one site to a line; + site adds another")
	}
	return site, err
}

func (c tuiClient) Name(ctx context.Context, site string) (string, error) {
	accounts, err := c.deps.accounts()
	if err != nil {
		return "", err
	}
	return freeAlias(ctx, accounts, site)
}

// Save refuses a second copy, as the popup's does, with *tui.SecondCopy. It
// asks in the terminal UI before a site is added to an account that keeps a
// secret. What lets agents do more, or runs a new command, is approved as at the
// terminal.
func (c tuiClient) Save(ctx context.Context, form tui.Form, ask tui.Ask) (string, error) {
	edit, err := c.edit(ctx, form)
	if err != nil {
		return "", err
	}
	if form.Alias == "" && !form.Anyway {
		accounts, err := c.deps.accounts()
		if err != nil {
			return "", drawable(err)
		}
		// A listing that fails does not stop a save, nor does an account that cannot
		// be read, which is not offered.
		saved, err := accounts.List(ctx, "")
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if same, ok := vault.SameUsername(saved.Accounts, edit.Account.Username, edit.Account.Origins); err == nil && ok && vault.ValidateAlias(same.Alias) == nil {
			return "", &tui.SecondCopy{Account: same}
		}
	}
	o := c.operations()
	o.grant.approve = askSites(edit.Account.Alias, ask)
	o.grant.loosen = c.deps.approveMoreOr(func(ctx context.Context, question string, _ func(string) error) (bool, error) {
		return ask(ctx, question)
	})
	saved, err := o.edit(ctx, form.Alias, form.SavedAt, edit)
	var unfinished *vault.UnfinishedRename
	var long *unaskableEdit
	switch {
	case errors.As(err, &long):
		at := &tui.FieldError{Place: tui.PlaceName, Message: long.Error()}
		if long.Site != "" {
			at.Place, at.Index = tui.PlaceSite, slices.Index(edit.Account.Origins, long.Site)
		}
		return "", at
	case errors.As(err, &unfinished):
		return "", &vault.UnfinishedRename{Err: drawable(err)}
	case errors.Is(err, vault.ErrNameTaken):
		return "", &tui.FieldError{Place: tui.PlaceName, Message: "another account has this name"}
	// The TUI tells these apart, and their messages repeat nothing.
	case errors.Is(err, vault.ErrChanged), errors.Is(err, context.Canceled):
		return "", err
	case err != nil:
		return "", drawable(err)
	}
	return saved.Alias, nil
}

// askSites is the terminal UI's approval of a change, which asks there about
// the sites that a kept secret is newly filled on.
func askSites(alias string, ask tui.Ask) func(context.Context, confirm.Change) error {
	return func(ctx context.Context, change confirm.Change) error {
		// The person has seen the rest of the change.
		if len(change.Added) == 0 {
			return nil
		}
		yes, err := ask(ctx, "Also fill "+alias+" on "+andList(change.Added)+"?")
		if err == nil && !yes {
			err = errDeclined
		}
		return err
	}
}

// UseAgain makes the previous password that was replaced at that time the
// password of the account that was shown, saved at savedAt.
func (c tuiClient) UseAgain(ctx context.Context, alias string, savedAt, replaced time.Time, ask tui.Ask) error {
	o := c.operations()
	o.grant.approve = askSites(alias, ask)
	_, err := o.useAgain(ctx, alias, savedAt, replaced)
	switch {
	case err == nil, errors.Is(err, vault.ErrChanged), errors.Is(err, context.Canceled):
		return err
	}
	return drawable(err)
}

// edit reads a form by the rules of account add. A refusal of one thing typed is
// a *tui.FieldError, which does not repeat it.
func (c tuiClient) edit(ctx context.Context, form tui.Form) (vault.Edit, error) {
	var none vault.Edit
	refuse := func(place tui.Place, index int, message string) (vault.Edit, error) {
		return none, &tui.FieldError{Place: place, Index: index, Message: message}
	}
	accounts, err := c.deps.accounts()
	if err != nil {
		return none, drawable(err)
	}
	var old vault.AccountSummary
	if form.Alias != "" {
		old, err = accounts.Lookup(ctx, form.Alias)
		if acrederr.IsCode(err, acrederr.UnknownAccount) {
			return none, vault.ErrChanged
		}
		if err != nil {
			return none, drawable(err)
		}
	}
	account := vault.Account{Agents: form.Agents, CreatedVia: vault.CreatedViaCLI, Match: map[string]string{}}
	edit := vault.Edit{AllowHTTP: form.AllowHTTP}

	for i, typed := range form.Sites {
		site := typed.Text
		// A saved site stays as it is, http included, whatever page of it is named.
		at := slices.IndexFunc(old.Origins, func(o string) bool { return vault.NamesSite(typed.Text, o) })
		saved := at >= 0
		if saved {
			site = old.Origins[at]
			if _, _, err := parseAccountOrigins([]string{site}, true); err != nil {
				return refuse(tui.PlaceSite, i, errSite.Error())
			}
		} else if site, err = c.Site(site, form.AllowHTTP); err != nil {
			return refuse(tui.PlaceSite, i, err.Error())
		}
		if typed.Match != "" {
			// A saved choice is not asked about again.
			if !(saved && typed.Match == old.Choice(site)) && vault.CheckSiteMatch(site, typed.Match) != nil {
				return refuse(tui.PlaceSite, i, "this site is for its host alone")
			}
			if had, ok := account.Match[site]; ok && had != typed.Match {
				return refuse(tui.PlaceSite, i, "one site is given two choices")
			}
			account.Match[site] = typed.Match
		}
		account.Origins = append(account.Origins, site)
		page, err := sitePage(typed.Text, site)
		if err != nil {
			return refuse(tui.PlaceSite, i, err.Error())
		}
		if page != "" && account.Page != "" && page != account.Page {
			return refuse(tui.PlaceSite, i, "an account opens one page, and another site has it")
		}
		account.Page = cmp.Or(account.Page, page)
	}
	if form.Alias != "" {
		account.Page = old.EditedPage(account.Origins, account.Page)
	}
	if len(account.Origins) == 0 {
		return refuse(tui.PlaceSite, 0, "an account needs a site")
	}

	account.Alias = strings.TrimSpace(form.Name)
	if account.Alias == "" && form.Alias == "" {
		if account.Alias, err = freeAlias(ctx, accounts, account.Origins[0]); err != nil {
			return none, drawable(err)
		}
	}
	// A name that is kept may be one that could not be saved today, which
	// Apply says.
	if account.Alias != form.Alias && vault.ValidateNewAlias(account.Alias) != nil {
		return refuse(tui.PlaceName, 0, vault.NameRule)
	}

	controlled := func(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }
	for _, v := range []struct {
		name           string
		input          tui.Input
		place          tui.Place
		value, command *string
	}{
		{vault.FieldUsername, form.Username, tui.PlaceUsername, &account.Username, &account.UsernameCommand},
		{vault.FieldPassword, form.Password, tui.PlacePassword, &account.Password, &account.PasswordCommand},
		{vault.FieldTOTP, form.TOTP, tui.PlaceTOTP, nil, &account.TOTPCommand},
	} {
		text := v.input.Text
		switch {
		case v.input.Keep:
			edit.Keep = append(edit.Keep, v.name)
		case v.input.Source == tui.Generated && v.name == vault.FieldPassword:
			if account.Password, err = vault.GeneratePassword(vault.GeneratedLength); err != nil {
				return none, err
			}
		case text == "":
		// A blank TOTP secret is none, which would remove the saved one unsaid.
		case v.name == vault.FieldTOTP && v.input.Source == tui.Typed && strings.TrimSpace(text) == "":
			return refuse(v.place, 0, "the TOTP secret is blank")
		case v.input.Source == tui.Command:
			if strings.TrimSpace(text) == "" {
				return refuse(v.place, 0, "the command is empty")
			}
			*v.command = text
		case v.name == vault.FieldUsername:
			if err := vault.CheckUsername(text); err != nil {
				return refuse(v.place, 0, err.Error())
			}
			*v.value = text
		case v.name == vault.FieldPassword:
			if controlled(text) {
				return refuse(v.place, 0, "a password has no control characters, such as a tab or a line break")
			}
			*v.value = text
		case controlled(text):
			return refuse(v.place, 0, "a TOTP secret has no control characters, such as a tab or a line break")
		default:
			// parseSeed's errors never hold the seed.
			if account.TOTP, err = parseSeed(text); err != nil {
				return refuse(v.place, 0, err.Error())
			}
		}
	}

	account.Values, account.SecretValues = map[string]string{}, map[string]string{}
	var names []string
	for i, field := range form.Fields {
		name := strings.TrimSpace(field.Name)
		names = append(names, name)
		if err := vault.CheckFieldNames(names); err != nil {
			return refuse(tui.PlaceFieldName, i, err.Error())
		}
		if field.Keep {
			edit.Keep = append(edit.Keep, name)
			continue
		}
		values := account.Values
		if field.Secret {
			values = account.SecretValues
		}
		values[name] = field.Value
		if err := vault.CheckFields(account.Values, account.SecretValues); err != nil {
			return refuse(tui.PlaceFieldValue, i, err.Error())
		}
	}
	edit.Account = account
	if form.Alias != "" {
		return edit, nil
	}
	// A new account has no Apply, which checks the whole.
	if _, err := account.Validate(form.AllowHTTP); err != nil {
		return none, drawable(err)
	}
	return edit, nil
}

// Remove removes the account that the person agreed to remove, and no later one
// of its name.
func (c tuiClient) Remove(ctx context.Context, summary vault.AccountSummary) error {
	o := c.operations()
	// The terminal UI has asked, naming what goes.
	o.grant.approve, o.grant.shown = nil, &shownAccount{&summary}
	err := o.remove(ctx, summary.Alias)
	if acrederr.IsCode(err, acrederr.UnknownAccount) {
		return vault.ErrChanged
	}
	if err != nil && !errors.Is(err, vault.ErrChanged) {
		return drawable(err)
	}
	return err
}
