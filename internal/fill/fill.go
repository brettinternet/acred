package fill

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

//go:embed page.js
var pageScript string

const (
	defaultCallTimeout = 5 * time.Second
	defaultSubmitWait  = 4 * time.Second
	pollInterval       = 50 * time.Millisecond
	// blockCheckTimeout bounds the calls that follow a submit with no secret.
	blockCheckTimeout = time.Second
)

// Filler fills and submits saved accounts in one browser.
type Filler struct {
	Browser  Browser
	Accounts *vault.Service
	Queue    *totp.Queue
	// CallTimeout bounds each browser call. Zero means 5 seconds.
	CallTimeout time.Duration
	// SubmitWait is how long a submitted secret may stay in the page before it
	// is cleared. Zero means 4 seconds.
	SubmitWait time.Duration
}

// Options selects the tab and whether to submit.
type Options struct {
	TargetID string // empty selects the one tab on an allowed origin
	Submit   bool
}

// Result reports what a fill did. It never holds a secret.
type Result struct {
	TargetID  string   `json:"target_id"`
	Origin    string   `json:"origin"`
	Filled    []string `json:"filled"` // "username", "password", or "totp"
	Submitted bool     `json:"submitted"`
}

// Login fills the username and password, or the username alone on the first
// step of an identifier-first sign-in.
func (f *Filler) Login(ctx context.Context, alias string, opts Options) (Result, error) {
	return f.fill(ctx, alias, "login", opts)
}

// TOTP fills the account's current verification code, waiting for its turn.
func (f *Filler) TOTP(ctx context.Context, alias string, opts Options) (Result, error) {
	return f.fill(ctx, alias, "totp", opts)
}

// scriptArgs is the page script's second argument.
type scriptArgs struct {
	Kind     string `json:"kind"`
	Digits   int    `json:"digits"`
	Submit   bool   `json:"submit"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Code     string `json:"code,omitempty"`
}

// scriptReply is what the page script returns. A Code is a refusal.
type scriptReply struct {
	Code      string              `json:"code"`
	Message   string              `json:"message"`
	Found     []map[string]string `json:"found"`
	Origin    string              `json:"origin"`
	Filled    []string            `json:"filled"`
	Submitted bool                `json:"submitted"`
	Left      bool                `json:"left"`
}

// session is one fill's realm and how far the fill has come, which decides what
// a failed call means.
type session struct {
	realm     Realm
	timeout   time.Duration
	inPage    bool // the secret may be in the page
	submitted bool // the form was submitted
}

// call runs one operation of the page script within the call deadline.
func (s *session) call(ctx context.Context, op string, args scriptArgs) (scriptReply, error) {
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	var reply scriptReply
	raw, err := s.realm.Call(callCtx, pageScript, op, args)
	if err != nil {
		return reply, s.fail(ctx, err)
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return reply, fmt.Errorf("page script %s: unexpected result", op)
	}
	if reply.Code != "" {
		details := map[string]any{}
		if len(reply.Found) > 0 {
			details["found"] = reply.Found
		}
		return reply, &acrederr.Error{Code: reply.Code, Message: reply.Message, Details: details}
	}
	return reply, nil
}

// fail maps the error of a browser call. ErrGone stays in the chain.
func (s *session) fail(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, ErrGone):
		return &acrederr.Error{
			Code:    acrederr.Navigated,
			Message: "the page navigated or closed before the fill finished",
			Details: map[string]any{"submitted": false},
			Err:     err,
		}
	case errors.Is(err, context.DeadlineExceeded):
		values := "nothing secret was put in the page"
		if s.inPage {
			values = "the values may still be in the page"
		}
		return &acrederr.Error{
			Code:    acrederr.PageUnresponsive,
			Message: "the page did not answer, possibly because a dialog is open; " + values,
			Details: map[string]any{"submitted": s.submitted},
			Err:     err,
		}
	}
	return err
}

func (f *Filler) fill(ctx context.Context, alias, kind string, opts Options) (result Result, err error) {
	account, err := f.Accounts.Lookup(ctx, alias)
	if err != nil {
		return Result{}, err
	}

	s := &session{timeout: f.CallTimeout}
	if s.timeout <= 0 {
		s.timeout = defaultCallTimeout
	}
	targetID, err := f.selectTab(ctx, s, account, opts.TargetID)
	if err != nil {
		return Result{}, err
	}
	if s.realm, err = f.open(ctx, s, targetID); err != nil {
		return Result{}, err
	}
	defer s.realm.Close()

	args := scriptArgs{Kind: kind, Digits: account.TOTPDigits, Submit: opts.Submit}
	if args.Digits == 0 {
		args.Digits = totp.DefaultDigits
	}
	reply, err := s.call(ctx, "origin", args)
	if err != nil {
		return Result{}, err
	}
	if !account.Matches(reply.Origin) {
		return Result{}, &acrederr.Error{
			Code:    acrederr.OriginNotAllowed,
			Message: fmt.Sprintf("account %q may not be filled on %s", alias, reply.Origin),
			Details: map[string]any{"origin": reply.Origin, "allowed": account.Origins},
		}
	}
	result = Result{TargetID: targetID, Origin: reply.Origin}

	// Every refusal the page can cause comes before a TOTP step is reserved or
	// the secret is read.
	if reply, err = s.call(ctx, "detect", args); err != nil {
		return Result{}, err
	}
	result.Filled = reply.Filled

	var reservation *totp.Reservation
	if kind == "totp" {
		if !account.HasTOTP {
			return Result{}, &acrederr.Error{
				Code:    acrederr.NoTOTP,
				Message: fmt.Sprintf("account %q has no TOTP", alias),
				Details: map[string]any{"alias": alias},
			}
		}
		if reservation, err = f.Queue.Reserve(alias, account.TOTPPeriod); err != nil {
			return Result{}, err
		}
		if err := reservation.Wait(ctx); err != nil {
			return Result{}, err
		}
		if _, err := s.call(ctx, "check", args); err != nil {
			return Result{}, err
		}
	}

	secret, err := f.Accounts.Reveal(ctx, account)
	if err != nil {
		return Result{}, err
	}
	// Only the commands of the fields being filled run.
	value := func(field, stored, command string) (string, error) {
		if command == "" {
			return stored, nil
		}
		return vault.RunCommand(ctx, field, command)
	}
	switch {
	case kind != "totp":
	case secret.TOTPCommand != "":
		// The command prints the current code; the reserved step has begun.
		if args.Code, err = vault.RunCommand(ctx, "totp", secret.TOTPCommand); err != nil {
			return Result{}, err
		}
		// The page script types one digit per box, so only a whole code goes in.
		if len(args.Code) != args.Digits || strings.Trim(args.Code, "0123456789") != "" {
			return Result{}, vault.CommandFailed("totp",
				fmt.Sprintf("exit status 0 with output that is not a %d-digit code", args.Digits))
		}
	default:
		args.Code = secret.TOTP.CodeAt(reservation.Step)
	}
	if slices.Contains(result.Filled, "username") {
		if args.Username, err = value("username", secret.Username, secret.UsernameCommand); err != nil {
			return Result{}, err
		}
	}
	if slices.Contains(result.Filled, "password") {
		if args.Password, err = value("password", secret.Password, secret.PasswordCommand); err != nil {
			return Result{}, err
		}
	}
	hasSecret := args.Code != "" || args.Password != ""

	// A fill that was to submit and failed, by a script error or a caller giving
	// up, must not leave the secret behind. An acrederr refusal has either
	// cleared it in the page or found a page that cannot be reached.
	s.inPage = hasSecret
	defer func() {
		if _, refused := errors.AsType[*acrederr.Error](err); err != nil && !refused && opts.Submit && s.inPage {
			_, _ = s.call(context.WithoutCancel(ctx), "clear", scriptArgs{})
		}
	}()

	reply, err = s.call(ctx, "fill", args)
	if err != nil {
		return Result{}, err
	}
	s.submitted = reply.Submitted
	result.Submitted = reply.Submitted
	if !opts.Submit {
		return result, nil
	}

	// From here on the document holds the values, so losing it is success.
	args = scriptArgs{}
	result.Submitted = true
	if _, err := s.call(ctx, "submit", args); err != nil {
		return submittedOr(result, err)
	}
	s.submitted = true
	if !hasSecret {
		s.timeout = min(s.timeout, blockCheckTimeout)
	}
	if err := f.awaitSubmit(ctx, s); err != nil {
		// Without a secret only a blocked submit matters: a page that cannot
		// answer, as with a dialog open, was still submitted.
		if !hasSecret && !acrederr.IsCode(err, acrederr.SubmitBlocked) {
			return result, nil
		}
		return submittedOr(result, err)
	}
	return result, nil
}

// submittedOr returns result if err says the document is gone, else err.
func submittedOr(result Result, err error) (Result, error) {
	if errors.Is(err, ErrGone) {
		return result, nil
	}
	return Result{}, err
}

// awaitSubmit waits for the page to drop the submitted secret, and clears it if
// the page keeps it. Without a secret it waits only while browser validation
// appears to block the submit. It refuses a submit still blocked at the end.
func (f *Filler) awaitSubmit(ctx context.Context, s *session) error {
	wait := f.SubmitWait
	if wait <= 0 {
		wait = defaultSubmitWait
	}
	deadline := time.Now().Add(wait)
	for {
		reply, err := s.call(ctx, "left", scriptArgs{})
		if err != nil || reply.Left {
			return err
		}
		if time.Now().After(deadline) {
			_, err := s.call(ctx, "clear", scriptArgs{})
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

// selectTab returns targetID, or the ID of the one page on an origin the
// account allows. Browser focus plays no part.
func (f *Filler) selectTab(ctx context.Context, s *session, account vault.AccountSummary, targetID string) (string, error) {
	if targetID != "" {
		return targetID, nil
	}
	pages, err := f.pages(ctx, s)
	if err != nil {
		return "", err
	}
	var matches []Page
	for _, p := range pages {
		if o, err := origin.Normalize(p.URL); err == nil && account.Matches(o) {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0].ID, nil
	case 0:
		return "", noMatchingTab(fmt.Sprintf("no tab is on an origin of account %q", account.Alias), pages)
	}
	return "", &acrederr.Error{
		Code:    acrederr.AmbiguousTab,
		Message: fmt.Sprintf("%d tabs are on an origin of account %q; pass a target ID", len(matches), account.Alias),
		Details: map[string]any{"candidates": candidates(matches)},
	}
}

func (f *Filler) pages(ctx context.Context, s *session) ([]Page, error) {
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	pages, err := f.Browser.Pages(callCtx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	return pages, nil
}

// open opens a realm, adding the open pages to a no_matching_tab refusal.
func (f *Filler) open(ctx context.Context, s *session, targetID string) (Realm, error) {
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	realm, err := f.Browser.Open(callCtx, targetID)
	switch {
	case acrederr.IsCode(err, acrederr.NoMatchingTab):
		pages, listErr := f.pages(ctx, s)
		if listErr != nil {
			return nil, listErr
		}
		return nil, noMatchingTab(err.Error(), pages)
	case err != nil:
		return nil, s.fail(ctx, err)
	}
	return realm, nil
}

func noMatchingTab(message string, pages []Page) error {
	return &acrederr.Error{
		Code:    acrederr.NoMatchingTab,
		Message: message,
		Details: map[string]any{"candidates": candidates(pages)},
	}
}

// candidates returns pages as a refusal may list them: a form submitted by GET
// leaves the password or code in the URL.
func candidates(pages []Page) []Page {
	listed := make([]Page, len(pages))
	for i, p := range pages {
		listed[i] = Page{ID: p.ID, URL: redactURL(p.URL)}
	}
	return listed
}

// redactURL keeps the scheme, host, and path of an http or https URL. Any other
// kind, such as view-source or data, may hold a secret anywhere after its
// scheme, so only the scheme is kept.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Scheme == "":
		return ""
	case u.Scheme == "http" || u.Scheme == "https":
		return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path, RawPath: u.RawPath}).String()
	}
	return u.Scheme + ":"
}
