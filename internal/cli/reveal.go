package cli

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// What showing or copying a password or secret field takes.
const (
	revealConfirm = "confirm"
	revealAllow   = "allow"
	revealDeny    = "deny"
)

// codeMargin is the least time a code has left when it is first handed out.
const codeMargin = 10 * time.Second

// accountDetail is what view tells of an account.
type accountDetail struct {
	vault.AccountSummary
	Values []accountValue
	Tokens []string // the names that its commands get, sorted
	// Previous are when the previous passwords were replaced, newest first. Each
	// asks, or is off, as the password would.
	Previous []time.Time
}

// accountValue is one value of an account, without what is secret.
type accountValue struct {
	Name    string
	Value   string // the username, or a further field that is not secret
	Secret  bool   // a password, TOTP code, or secret field
	Command bool   // a command prints it
	Asks    bool   // reveal asks the person first
	Off     bool   // reveal refuses it
}

// view returns the username and what the metadata holds. It says which values
// come from a command, which is in the secret, and runs none.
func (o operations) view(ctx context.Context, alias string) (accountDetail, error) {
	var none accountDetail
	if !o.grant.view {
		return none, refuse("view")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return none, err
	}
	summary, err := accounts.Lookup(ctx, alias)
	if err != nil {
		return none, err
	}
	account, err := accounts.Reveal(ctx, summary)
	if err != nil {
		return none, err
	}
	withheld := o.withheld() != nil
	detail := accountDetail{AccountSummary: summary, Tokens: tokenNames(account)}
	for _, previous := range account.Previous {
		detail.Previous = append(detail.Previous, previous.Replaced)
	}
	for _, name := range summary.Fields {
		value := accountValue{Name: name}
		switch {
		case name == vault.FieldUsername:
			value.Value, value.Command = account.Username, account.UsernameCommand != ""
		case name == vault.FieldTOTP:
			value.Secret, value.Command = true, account.TOTPCommand != ""
			if o.grant.inBrowser {
				value.Off, value.Asks = withheld, !withheld && o.grant.secrets == revealConfirm
			}
		case name == vault.FieldPasskey:
			// Its private key is never shown or copied.
			value.Secret, value.Off = true, true
		case name == vault.FieldPassword || slices.Contains(summary.SecretFields, name):
			value.Secret, value.Command = true, name == vault.FieldPassword && account.PasswordCommand != ""
			value.Off, value.Asks = withheld, !withheld && o.grant.secrets == revealConfirm
		default:
			value.Value = summary.Values[name]
		}
		detail.Values = append(detail.Values, value)
	}
	return detail, nil
}

// revealed is one value of an account, as a fill would enter it.
type revealed struct {
	Value  string
	Secret bool      // a password, TOTP code, or secret field
	Until  time.Time // when a code ends, else zero
}

// reveal returns one value of an account, for the person who asked, who is to
// show or copy it, as operation says. No command prints it. A refusal is
// decided from the metadata, and comes before the secret is read, a command
// runs, or the person is asked. savedAt is that of the account the client was
// shown, and zero for a client that names none. A replaced that is not zero
// asks for the previous password that was replaced then, which takes what the
// password does.
func (o operations) reveal(
	ctx context.Context, operation, alias, field string, savedAt, replaced time.Time,
) (revealed, error) {
	var none revealed
	if !o.grant.reveal {
		return none, refuse("reveal")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return none, err
	}
	summary, err := accounts.Lookup(ctx, alias)
	if err != nil {
		return none, err
	}
	if !savedAt.IsZero() && !summary.SavedAt.Equal(savedAt) {
		return none, changedSinceShown()
	}
	noValue := func(message string) (revealed, error) {
		return none, &acrederr.Error{
			Code: acrederr.NoValue, Message: message,
			Details: map[string]any{"alias": summary.Alias},
		}
	}
	_, plain := summary.Values[field]
	secret := false
	switch {
	case !replaced.IsZero():
		// The account need not have a password now.
		if field != vault.FieldPassword {
			return noValue("only a password has previous ones")
		}
		secret = true
		if err := o.allowSecret(ctx, operation, accounts, summary, field, true); err != nil {
			return none, err
		}
	case !slices.Contains(summary.Fields, field):
		return noValue("account " + shown(summary.Alias) + " has no such field")
	case plain:
		return revealed{Value: summary.Values[field]}, nil
	case field == vault.FieldUsername:
		if summary.Username != "" {
			return revealed{Value: summary.Username}, nil
		}
		// A command prints it, which takes no approval and so does not run here.
		if o.grant.inBrowser {
			return none, notPermitted("a username that a command prints is not shown or copied here", nil)
		}
	case field == vault.FieldTOTP:
		if o.grant.inBrowser {
			if err := o.allowSecret(ctx, operation, accounts, summary, field, false); err != nil {
				return none, err
			}
		}
		return o.code(ctx, accounts, summary)
	case field == vault.FieldPassword || slices.Contains(summary.SecretFields, field):
		secret = true
		if err := o.allowSecret(ctx, operation, accounts, summary, field, false); err != nil {
			return none, err
		}
	default:
		return noValue("this field has no value to show or copy")
	}

	account, err := accounts.Reveal(ctx, summary)
	if err != nil {
		return none, err
	}
	if !replaced.IsZero() {
		previous, ok := account.PreviousAt(replaced)
		if !ok {
			return none, changedSinceShown()
		}
		return revealed{Value: previous.Password, Secret: true}, nil
	}
	value, command := account.SecretValues[field], ""
	switch field {
	case vault.FieldUsername:
		value, command = account.Username, account.UsernameCommand
	case vault.FieldPassword:
		value, command = account.Password, account.PasswordCommand
	}
	if command != "" {
		if value, err = accounts.RunCommand(ctx, account, field); err != nil {
			return none, err
		}
	}
	return revealed{Value: value, Secret: secret}, nil
}

// allowSecret refuses a value that the setting withholds, and asks the person
// where the setting says to.
func (o operations) allowSecret(
	ctx context.Context, operation string, accounts *vault.Service, summary vault.AccountSummary,
	field string, previous bool,
) error {
	if err := o.withheld(); err != nil {
		return err
	}
	if o.grant.secrets != revealConfirm {
		return nil
	}
	if err := o.askToReveal(ctx, confirm.Change{Operation: operation, Alias: summary.Alias, Field: field, Previous: previous}); err != nil {
		return err
	}
	// The account may have been saved again while the person was asked.
	now, err := accounts.Current(ctx, summary.Alias)
	if err != nil {
		return err
	}
	if unchanged(&summary, now) != nil {
		return changedSinceShown()
	}
	return nil
}

func changedSinceShown() error {
	return notPermitted("the account changed since it was shown; nothing was shown or copied", nil)
}

// withheld is why a password or secret field cannot be had, or nil.
func (o operations) withheld() error {
	setting := o.grant.secretsSetting
	switch o.grant.secrets {
	case revealAllow:
		return nil
	case revealConfirm:
		err := o.deps.unaskable()
		if err == nil {
			return nil
		}
		why := "No way to ask you here"
		if errors.Is(err, errOverSSH) {
			why = "No Touch ID over SSH"
		}
		return notPermitted(why+" · set "+setting+" to allow", nil)
	}
	return notPermitted(setting+" is deny · set it to confirm or allow", nil)
}

// askToReveal asks the person whether secrets may be handed out: one value to
// show or copy, or all of them in a backup or an export.
func (o operations) askToReveal(ctx context.Context, change confirm.Change) error {
	allow := " · set " + o.grant.secretsSetting + " to allow"
	if _, err := change.Text(); err != nil {
		return notPermitted("Too long a name to ask about"+allow, nil)
	}
	err := confirm.ErrUnavailable
	if o.grant.approve != nil {
		err = o.grant.approve(ctx, change)
	}
	switch {
	case err == nil:
		if o.grant.reread != nil {
			return o.grant.reread()
		}
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, confirm.ErrUnavailable):
		return notPermitted("No way to ask you here"+allow, nil)
	case errors.Is(err, extension.ErrQuestionOpen):
		return notPermitted("another question is open; answer it, then try again", nil)
	case errors.Is(err, errDeclined), errors.Is(err, errUnanswered):
		if change.Operation == confirm.Backup || change.Operation == confirm.Export {
			return notPermitted("not approved", nil)
		}
		return notPermitted("not approved, so nothing was shown or copied", nil)
	}
	return notPermitted("acred cannot ask for a confirmation: "+err.Error(), nil)
}

// codes keeps the code handed out for each account until it ends, so that
// asking again takes no further period.
type codes struct {
	mu    sync.Mutex
	given map[codeOf]revealed
}

type codeOf struct {
	alias   string
	savedAt time.Time
}

// get returns the code of key while it is valid: its end is ahead, and no
// further than its period, which it would be by a clock that was set back.
func (c *codes) get(key codeOf, now time.Time, period time.Duration) (revealed, bool) {
	if c == nil {
		return revealed{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	code, ok := c.given[key]
	left := code.Until.Sub(now)
	return code, ok && left > 0 && left <= period
}

// put keeps a code for as long as it has left.
func (c *codes) put(key codeOf, code revealed, left time.Duration) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.given == nil {
		c.given = map[codeOf]revealed{}
	}
	c.given[key] = code
	time.AfterFunc(left, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		// A later code of the same account stays.
		if c.given[key].Until.Equal(code.Until) {
			delete(c.given, key)
		}
	})
}

// code is the current TOTP code, of a period of the queue that no fill is given.
// The secret is read only once that period has begun.
func (o operations) code(
	ctx context.Context, accounts *vault.Service, summary vault.AccountSummary,
) (revealed, error) {
	var none revealed
	now := time.Now
	if o.deps.Queue.Now != nil {
		now = o.deps.Queue.Now
	}
	key := codeOf{summary.Alias, summary.SavedAt}
	if code, ok := o.deps.codes.get(key, now(), summary.TOTPPeriod); ok {
		return code, nil
	}
	// The queue of the fills, so that the markers are shared.
	queue := &totp.Queue{CacheDir: o.deps.Queue.CacheDir, Now: o.deps.Queue.Now, Margin: codeMargin}
	// A store or command that was slow can use up the period, so try once more.
	for range 2 {
		reservation, err := queue.Reserve(summary.Alias, summary.TOTPPeriod)
		if err != nil {
			return none, err
		}
		if err := reservation.Wait(ctx); err != nil {
			return none, err
		}
		account, err := accounts.Reveal(ctx, summary)
		if err != nil {
			return none, err
		}
		code := revealed{Secret: true, Until: reservation.Start.Add(summary.TOTPPeriod)}
		if account.TOTPCommand != "" {
			code.Value, err = accounts.RunTOTPCommand(ctx, account, summary.TOTPDigits)
			if err != nil {
				return none, err
			}
		} else {
			code.Value = account.TOTP.CodeAt(reservation.Step)
		}
		// A period shorter than the margin never has that much left.
		if code.Until.Sub(now()) >= min(codeMargin, summary.TOTPPeriod/2) {
			o.deps.codes.put(key, code, code.Until.Sub(now()))
			return code, nil
		}
	}
	return none, &acrederr.Error{
		Code:    acrederr.SourceFailed,
		Message: "the code was ready only as its period ended; try again",
		Details: map[string]any{"field": vault.FieldTOTP},
	}
}
