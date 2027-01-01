package fill

import (
	"context"
	"fmt"
	"slices"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// NewPassword is a person's fill of a form that sets a password: one that signs
// up, or with Change one that changes a password. The form is not submitted.
type NewPassword struct {
	TargetID string
	// Account is the one to fill. Without Change it need not be saved yet: its
	// alias, sites, and field names then say what it will be.
	Account vault.AccountSummary
	// Change fills the previous password into the current one's input.
	Change bool
	// Ready is called once the page is checked, before anything is read or
	// written, with the origin that is to be filled, empty where nothing is, and
	// the length of the password to make for it. It saves the account where that
	// is to be done, and returns it as it is to be filled.
	Ready func(ctx context.Context, origin string, length int) (vault.AccountSummary, error)
}

// SetPassword fills a form that sets or changes a password. The page is read
// before Ready, so that a form that is unclear or takes too short a password is
// refused before anything is saved. A result with nothing filled is of a new
// account on a page with no such form, or of another site.
func (f *Filler) SetPassword(ctx context.Context, in NewPassword) (result Result, err error) {
	s := &session{timeout: f.CallTimeout}
	if s.timeout <= 0 {
		s.timeout = defaultCallTimeout
	}
	if err := checkScript(f.Browser.ScriptDigest()); err != nil {
		return Result{}, err
	}
	// Deferred first, so that it runs after the clearing. A failure still says
	// which page it was on.
	defer func() {
		if err != nil {
			result, err = Result{Origin: s.page}, s.leaves(err)
		}
	}()
	if s.realm, err = f.open(ctx, s, in.TargetID, Options{TargetID: in.TargetID, Person: true}); err != nil {
		return Result{}, err
	}
	defer s.realm.Close()

	reply, err := s.call(ctx, "origin", scriptArgs{})
	if err != nil {
		return Result{}, err
	}
	s.page = reply.Origin
	account := in.Account
	result = Result{Alias: account.Alias, Target: in.TargetID, Origin: reply.Origin}
	// A new account may be saved on a page it is not for, and fills nothing there.
	if fit := account.Fit(reply.Origin, true); !fit.Allowed() {
		if in.Change {
			return Result{}, notOnSite(account, reply.Origin, fit, "")
		}
		_, err := in.Ready(ctx, "", vault.GeneratedLength)
		return result, err
	}

	args := scriptArgs{
		Sets: "create", Only: []string{FieldNewPassword}, Have: account.Fields,
		Digits: totp.DefaultDigits, Person: true,
	}
	if in.Change {
		args.Sets = "change"
	}
	if reply, err = s.call(ctx, "detect", args); err != nil {
		return Result{}, err
	}
	if reply.Absent {
		_, err := in.Ready(ctx, "", vault.GeneratedLength)
		return result, err
	}
	length := vault.GeneratedLength
	if reply.Limit > 0 {
		length = min(length, reply.Limit)
	}
	if length < vault.MinGeneratedLength {
		return Result{}, &acrederr.Error{
			Code: acrederr.NoField,
			Message: fmt.Sprintf("the site takes at most %d characters, and acred makes no password shorter than %d",
				reply.Limit, vault.MinGeneratedLength),
		}
	}
	result.Filled = reply.Filled
	if account, err = in.Ready(ctx, result.Origin, length); err != nil {
		return Result{}, err
	}
	// The page may have left while the person was asked.
	if _, err = s.call(ctx, "check", args); err != nil {
		return Result{}, err
	}
	secret, err := f.Accounts.Reveal(ctx, account)
	if err != nil {
		return Result{}, err
	}
	if slices.Contains(result.Filled, vault.FieldUsername) {
		args.Username = secret.Username
		if secret.UsernameCommand != "" {
			if args.Username, err = f.Accounts.RunCommand(ctx, secret, vault.FieldUsername); err != nil {
				return Result{}, err
			}
			// Nor does a page that left while it ran.
			if _, err = s.call(ctx, "check", args); err != nil {
				return Result{}, err
			}
		}
	}
	if args.Password = secret.Password; args.Password == "" {
		return Result{}, &acrederr.Error{Code: acrederr.NoValue, Message: "this account has no stored password"}
	}
	if slices.Contains(result.Filled, vault.FieldPassword) {
		if len(secret.Previous) == 0 {
			return Result{}, &acrederr.Error{Code: acrederr.NoValue, Message: "this account has no previous password"}
		}
		args.Previous = secret.Previous[0].Password
	}
	s.inPage = true
	defer func() {
		if err != nil {
			unanswered := acrederr.IsCode(err, acrederr.PageUnresponsive)
			reply, clearErr := s.call(context.WithoutCancel(ctx), "clear", scriptArgs{Tell: true, Unanswered: unanswered})
			s.cleared = clearErr == nil && !reply.Kept
		}
	}()
	s.wrote = true
	if reply, err = s.call(ctx, "fill", args); err != nil {
		return Result{}, err
	}
	s.submitted, result.Submitted = reply.Submitted, reply.Submitted
	if !result.Submitted {
		// The values are in the page whether or not the cursor moves.
		_, _ = s.call(ctx, "focus", scriptArgs{})
	}
	return result, nil
}
