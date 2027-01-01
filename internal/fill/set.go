package fill

import (
	"context"
	"errors"
	"fmt"
	"maps"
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
	// written. It saves the account where that is to be done, and returns it as it
	// is to be filled.
	Ready func(context.Context, Checked) (vault.AccountSummary, error)
}

// Checked is a page that SetPassword has looked at.
type Checked struct {
	// Origin is the one to be filled, empty where nothing is.
	Origin string
	// Length is that of the password to make for the page.
	Length int
	// Previous says that the previous password goes into the current one's input.
	Previous bool
	// StillThere checks the page again, which is called between an approval and
	// the save.
	StillThere func(context.Context) error
}

// SetPassword fills a form that sets or changes a password. The page is read
// before Ready, so that a form that is unclear or takes too short a password is
// refused before anything is saved. A result with nothing filled is of a new
// account on a page with no such form, of another site, or that cannot be read.
// The form is one fill: it is not submitted or followed, so the result has no
// Steps and no Ended.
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
	account := in.Account
	result = Result{Alias: account.Alias, Target: in.TargetID}
	// Nothing to fill: a new account is saved all the same.
	unfilled := func() (Result, error) {
		_, err := in.Ready(ctx, Checked{
			Length: vault.GeneratedLength, StillThere: func(context.Context) error { return nil },
		})
		return result, err
	}
	if s.realm, err = f.open(ctx, s, in.TargetID, Options{TargetID: in.TargetID, Person: true}); err != nil {
		// The browser lets no script into its own pages, a web store, or an error
		// page, and the extension may have no access to one.
		if !in.Change && (acrederr.IsCode(err, acrederr.Navigated) || acrederr.IsCode(err, acrederr.NotPermitted)) {
			return unfilled()
		}
		return Result{}, err
	}
	defer s.realm.Close()

	reply, err := s.call(ctx, "origin", scriptArgs{})
	if err != nil {
		return Result{}, err
	}
	s.page, result.Origin = reply.Origin, reply.Origin
	// A new account may be saved on a page it is not for, and fills nothing there.
	if fit := account.Fit(reply.Origin, true); !fit.Allowed() {
		if in.Change {
			return Result{}, notOnSite(account, reply.Origin, fit, "")
		}
		return unfilled()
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
		return unfilled()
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
	if reply.Least > length {
		return Result{}, &acrederr.Error{
			Code: acrederr.NoField,
			Message: fmt.Sprintf("the site takes no password shorter than %d characters, and acred makes one of %d",
				reply.Least, length),
		}
	}
	result.Filled = reply.Filled
	stillThere := func(ctx context.Context) error {
		reply, err := s.call(ctx, "check", args)
		// Nor is a password kept that the page no longer takes.
		if err == nil && (reply.Limit > 0 && reply.Limit < length || reply.Least > length) {
			err = &acrederr.Error{Code: acrederr.NoField}
		}
		if refused, ok := errors.AsType[*acrederr.Error](err); ok {
			return &acrederr.Error{
				Code:    refused.Code,
				Message: "the page changed before the save, so nothing was saved; try again",
			}
		}
		return err
	}
	if account, err = in.Ready(ctx, Checked{
		Origin: result.Origin, Length: length, StillThere: stillThere,
		Previous: slices.Contains(result.Filled, vault.FieldPassword),
	}); err != nil {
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
		// A page may send what is in it, whatever it then does with the form. With
		// no answer, it is not known that it had nothing yet.
		if reply.Placed || reply.Code == "" {
			err = maybeSent(err)
		}
		return Result{}, err
	}
	s.submitted, result.Submitted = reply.Submitted, reply.Submitted
	if !result.Submitted {
		// The values are in the page whether or not the cursor moves.
		_, _ = s.call(ctx, "focus", scriptArgs{})
	}
	return result, nil
}

// maybeSent is the failure of a fill after its new password was, or may have
// been, in the page, so that the site may have it.
func maybeSent(err error) error {
	refused, ok := errors.AsType[*acrederr.Error](err)
	if !ok {
		return err
	}
	said := *refused
	if errors.Is(err, ErrGone) {
		said.Message = "the page changed"
	}
	said.Message += "; the site may have the new password; " + lookFirst
	said.Details = maps.Clone(said.Details)
	delete(said.Details, "submitted")
	return &said
}
