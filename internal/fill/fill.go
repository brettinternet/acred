package fill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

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
	// LookWait is how long after a page has loaded the next step of a sign-in is
	// looked for. Zero means 5 seconds.
	LookWait time.Duration
}

// Options says what to fill, where, and whether to submit.
type Options struct {
	// Alias names the account. Empty takes the one pair of open tab and saved
	// account that fits best: see vault.AccountSummary.Fit.
	Alias string
	// Only names the fields to fill, as ParseOnly returns them. Empty signs in:
	// it fills whichever sign-in fields the page shows.
	Only     []string
	TargetID string // empty selects the tab
	Submit   *bool  // nil submits a sign-in and not a fill of Only
	// Person says that a person started the fill and sees the page: a form that
	// asks for more than is filled is not submitted, and after a fill that was
	// not submitted the cursor goes on what is left.
	Person bool
	// Open has a person's sign-in with a named account open the account's page
	// and sign in there, where no tab fits it, or the one that does has no sign-in
	// form and the account has a page kept.
	Open bool
	// Opened says that TargetID is a tab that the client opened on the account's
	// page for this fill of a person's.
	Opened bool
	// Found, if set, is told, as the fill ends, the account it was about, the
	// fields of the pages that were sent, or may have been, and the
	// origin of its page, and that of the frame it took where that is another, each
	// empty if it did not come to that. Where the fill
	// named no tab and only one was open, that one's is the page. It may name an
	// account that the result does not, so it is not for the client.
	Found func(alias, origin, frame string, sent []string)
	// Reaches reports whether the client reaches the account of this name. An
	// account it does not reach is as one turned off for agents. Nil reaches all.
	Reaches func(alias string) bool

	// Approve asks the person before an agent's fill of an account set to
	// confirm, and before a person's under AskPerson, naming the page's origin.
	// Nil is a client that cannot ask, which may not make such a fill.
	Approve func(ctx context.Context, account vault.AccountSummary, origin, frame string) error
	// Widen asks the person before an agent uses an account on another host of
	// its website, adds that origin on a yes, and returns the account as it is
	// then. Its question stands for Approve's too. Nil, or ErrCannotAsk, is a
	// client that cannot ask, which is refused as for any other site.
	Widen func(ctx context.Context, account vault.AccountSummary, origin string) (vault.AccountSummary, error)
	// AskPerson has Approve asked before a person's fill too, whatever the
	// account says of agents.
	AskPerson bool
	// Reach is what an acred command must add to reach the store, for remedies.
	Reach string
	// Deadline is when an agent's call ends, or zero. It bounds the wait for an
	// approval, and after one everything up to the first write to the page.
	Deadline time.Time

	// CannotReplace, if set, is why Replace cannot ask. It refuses the
	// replacement of a passkey before the person is asked anything.
	CannotReplace error
	// Authorize refuses a client that may not save the account. Nil refuses
	// every FieldNewPasskey.
	Authorize func(vault.AccountSummary) error
	// Replace asks before the account's passkey is replaced. Nil is a client
	// that cannot ask, which may not replace one.
	Replace func(context.Context, vault.AccountSummary) error
}

func (o Options) reaches(alias string) bool { return o.Reaches == nil || o.Reaches(alias) }

// address is a tab's address as the client of the fill may be shown it, which is
// an agent's unless a person started the fill.
func (o Options) address(raw string) string {
	if o.Person {
		return PersonURL(raw)
	}
	return AgentURL(raw)
}

// refuseDenied refuses an agent's fill of an account that is turned off for
// agents.
func refuseDenied(account vault.AccountSummary, person bool) error {
	if person || account.Agents != vault.AgentsDeny {
		return nil
	}
	return turnedOff(account.Alias)
}

// turnedOff is the refusal of an account that is turned off for agents, and of
// any name the client does not reach, whether or not an account has it.
func turnedOff(alias string) error {
	return &acrederr.Error{
		Code:    acrederr.NotPermitted,
		Message: fmt.Sprintf("the person has turned off account %q for agents", alias),
		Details: map[string]any{"alias": alias},
	}
}

// approve has a fill approved where it takes that, which is an agent's of an
// account set to confirm and a person's under AskPerson, and reports whether it
// asked.
func approve(
	ctx context.Context, account vault.AccountSummary, origin, frame string, opts Options,
) (bool, error) {
	takes := account.Agents == vault.AgentsConfirm
	if opts.Person {
		takes = opts.AskPerson
	}
	if !takes {
		return false, nil
	}
	if opts.Approve == nil {
		return false, &acrederr.Error{
			Code:    acrederr.NotPermitted,
			Message: fmt.Sprintf("account %q is set to confirm for agents, and this client cannot ask", account.Alias),
			Details: map[string]any{"alias": account.Alias},
		}
	}
	if !opts.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, opts.Deadline)
		defer cancel()
	}
	return true, opts.Approve(ctx, account, origin, frame)
}

// ErrCannotAsk is a Widen with no way to ask the person.
var ErrCannotAsk = errors.New("there is no way to ask the person here")

// consent has an agent's fill of an account approved where it takes that, and
// reports whether it asked, with the account as it is then. On another host of
// its website the one question is whether agents may use the account there.
func consent(
	ctx context.Context, account vault.AccountSummary, origin, frame string, opts Options,
) (bool, vault.AccountSummary, error) {
	if opts.Person || account.Fit(origin, false) != vault.FitAsk {
		asked, err := approve(ctx, account, origin, frame, opts)
		return asked, account, err
	}
	if opts.Widen == nil {
		return false, account, notOnSite(account, origin, vault.FitAsk, opts.Reach)
	}
	if !opts.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, opts.Deadline)
		defer cancel()
	}
	widened, err := opts.Widen(ctx, account, origin)
	switch {
	case errors.Is(err, ErrCannotAsk):
		return false, account, notOnSite(account, origin, vault.FitAsk, opts.Reach)
	case err != nil:
		return false, account, err
	}
	return true, widened, nil
}

// notOnSite refuses a page that the account does not fit, or not without a
// question that cannot be put.
func notOnSite(account vault.AccountSummary, site string, fit vault.Fit, reach string) error {
	refusal := &acrederr.Error{
		Code:    acrederr.OriginNotAllowed,
		Message: "this account is not for this site",
		Details: map[string]any{"alias": account.Alias, "origin": site, "allowed": account.AgentSites()},
	}
	if fit == vault.FitAsk || fit == vault.FitHost {
		refusal.Message = "this account is for the same website, and agents use it only on its sites; " +
			"the person can add this one to it"
		options := reach
		var insecure bool
		for _, s := range append(slices.Clone(account.Origins), site) {
			options += " --site " + vault.ShellQuote(s)
			_, err := origin.ParseAccountOrigin(s, false)
			insecure = insecure || err != nil
		}
		// account add asks for it again.
		if insecure {
			options += " --allow-http"
		}
		advice := "to add it, save the account again with every site: " +
			vault.AccountCommand("acred account add", account.Alias, options)
		// account add takes no such name, and no command reaches some.
		if vault.ValidateAlias(account.Alias) != nil {
			advice = "to add it, rename the account; " + vault.NoCommand
		} else if vault.ValidateNewAlias(account.Alias) != nil {
			advice = "to add it, first rename the account, since " + vault.NameRule + ": " +
				vault.AccountCommand("acred account edit", account.Alias, " --name <new name>"+reach)
		}
		refusal.Details["advice"] = advice
	}
	return refusal
}

// beforeWriting bounds, by the end of the call, what comes between an approval
// and the first write. A fill that asked nothing is not bounded.
func beforeWriting(ctx context.Context, asked bool, opts Options) (context.Context, context.CancelFunc) {
	if !asked || opts.Deadline.IsZero() {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, opts.Deadline)
}

// OutOfTime refuses a fill that did not get to write within its call.
func OutOfTime(account vault.AccountSummary) error {
	return &acrederr.Error{
		Code: acrederr.OutOfTime,
		Message: fmt.Sprintf("the person approved the use of account %q, but the time of this call was used up "+
			"after that; nothing was filled, so try again", account.Alias),
		Details: map[string]any{"alias": account.Alias},
	}
}

// Retry is what to fill instead of a sign-in on a page that asks for a new
// password. It is in that refusal's details as retry.
type Retry struct {
	Only   []string `json:"only"`
	Submit bool     `json:"submit"`
}

// Result reports what a fill did. It never holds a secret.
type Result struct {
	// Alias is left out, and AliasWithheld says why, for an agent that named
	// none, once a list would no longer tell it of the account or the store cannot
	// be read.
	Alias  string `json:"alias,omitempty"`
	Target string `json:"target"`
	Origin string `json:"origin"`
	// Frame is the origin of the frame that was filled, if it was not the page's
	// main frame.
	Frame     string   `json:"frame,omitempty"`
	Filled    []string `json:"filled"` // field names
	Submitted bool     `json:"submitted"`
	// Steps is how many pages of a sign-in were filled, and Ended why it ended.
	// Both are left out of a fill that is one step by its options, and of one that
	// sets a password.
	Steps int    `json:"steps,omitempty"`
	Ended string `json:"ended,omitempty"`
	// AskedFor is the field that a page asked for again.
	AskedFor string   `json:"asked_for,omitempty"`
	Refusal  *Refusal `json:"refusal,omitempty"`
	// Advice is Ending, for a client that shows it.
	Advice string `json:"advice,omitempty"`
	// Passkey is set by a fill of vault.FieldPasskey or FieldNewPasskey alone.
	Passkey       *PasskeyResult `json:"passkey,omitempty"`
	AliasWithheld string         `json:"alias_withheld,omitempty"`
	// NoForm is the host of a page that was opened and showed no sign-in form, so
	// that nothing was filled.
	NoForm string `json:"no_form,omitempty"`
}

// unlisted is why an agent that named no account is not told which one it was.
const unlisted = "the account was turned off for agents, removed, or renamed during this call"

// unread is why such an agent is not told where whether the account changed
// cannot be told.
const unread = "acred could not read the store%s, so it cannot tell whether the account changed"

// FieldNewPassword names the inputs that set a password, as when registering.
// It is filled with the account's password, and only when listed.
const FieldNewPassword = "new-password" // gitleaks:allow (a field name)

// OnlyNames lists the names that may be listed to be filled, in the order they
// are filled.
func OnlyNames() []string {
	return []string{
		vault.FieldUsername, vault.FieldPassword, FieldNewPassword, vault.FieldTOTP, vault.FieldPasskey, FieldNewPasskey,
	}
}

// valueOf returns the name of the account's value that field is filled with.
func valueOf(field string) string {
	if field == FieldNewPassword {
		return vault.FieldPassword
	}
	return field
}

// ParseOnly checks the names of the fields to fill, and returns each once: those
// of OnlyNames in the order they are filled, then the others, trimmed. Which
// named fields exist is known only with the account. Its error never quotes a
// name, which may be a secret typed by mistake.
func ParseOnly(names []string) ([]string, error) {
	known := OnlyNames()
	var named []string
	listed := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		switch {
		case slices.Contains(known, name):
			listed[name] = true
		case !vault.ValidFieldName(name):
			return nil, fmt.Errorf("unknown field name; the fields are %s, and an account's further fields", strings.Join(known, ", "))
		case !slices.ContainsFunc(named, func(n string) bool { return strings.EqualFold(n, name) }):
			named = append(named, name)
		}
	}
	if listed[vault.FieldPassword] && listed[FieldNewPassword] {
		return nil, fmt.Errorf("%s and %s are the same stored value; name one", vault.FieldPassword, FieldNewPassword)
	}
	for _, alone := range []string{vault.FieldPasskey, FieldNewPasskey} {
		if listed[alone] && len(listed)+len(named) > 1 {
			return nil, fmt.Errorf("list %s alone", alone)
		}
	}
	only := slices.DeleteFunc(known, func(f string) bool { return !listed[f] })
	return append(only, named...), nil
}

// resolveOnly returns only with each named field as the account spells it. Its
// error does not quote a name the account does not have.
func resolveOnly(account vault.AccountSummary, only []string) ([]string, error) {
	resolved := slices.Clone(only)
	for i, name := range only {
		if slices.Contains(OnlyNames(), name) {
			continue
		}
		j := slices.IndexFunc(account.Fields, func(f string) bool { return strings.EqualFold(f, name) })
		if j < 0 {
			return nil, &acrederr.Error{
				Code:    acrederr.NoValue,
				Message: "this account has no field of a name listed; it has " + strings.Join(account.Fields, ", "),
				Details: map[string]any{"alias": account.Alias, "fields": account.Fields},
			}
		}
		resolved[i] = account.Fields[j]
	}
	return resolved, nil
}

// scriptFields returns the account's named fields to look for: all of them,
// since one that is not listed still keeps its input from the username and
// password. A value that is not secret is checked against its input from the
// first call; a secret one is added once the secret is read.
func scriptFields(account vault.AccountSummary) []scriptField {
	var fields []scriptField
	for _, name := range account.Fields {
		// A passkey is in no input.
		if slices.Contains(OnlyNames(), name) {
			continue
		}
		fields = append(fields, scriptField{
			Name: name, Secret: slices.Contains(account.SecretFields, name), Value: account.Values[name],
		})
	}
	return fields
}

// scriptField is a named field as the page script takes it.
type scriptField struct {
	Name   string `json:"name"`
	Secret bool   `json:"secret"`
	Value  string `json:"value,omitempty"`
}

// scriptArgs is the page script's second argument.
type scriptArgs struct {
	Only   []string      `json:"only,omitempty"`
	Have   []string      `json:"have,omitempty"` // the fields the account has values for
	Named  []scriptField `json:"named,omitempty"`
	Digits int           `json:"digits"`
	Submit bool          `json:"submit"`
	Person bool          `json:"person,omitempty"`
	Next   bool          `json:"next,omitempty"`  // a step after the first of a sign-in
	After  bool          `json:"after,omitempty"` // a secret was given by an earlier step
	// Unseen has a page that the person neither saw nor gave refuse a form that
	// asks only for an unmarked username.
	Unseen   bool   `json:"unseen,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Code     string `json:"code,omitempty"`
	// Sets is "create" or "change" for a form that sets or changes a password:
	// see SetPassword. Previous is then what the current password's input takes.
	Sets     string `json:"sets,omitempty"`
	Previous string `json:"previous,omitempty"`
	// Unanswered tells "clear" that a call ran out, not that the fill failed or
	// was given up: a page that has submitted by itself is then left to send its
	// values.
	Unanswered bool `json:"unanswered,omitempty"`
	// Tell has "clear" answer whether it left a secret, not whether the fill
	// failed.
	Tell bool `json:"tell,omitempty"`
	// Keep has "frames" remember the frame element in this place.
	Keep *int `json:"keep,omitempty"`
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
	More      bool                `json:"more"` // the form asks for more than is filled
	Kept      bool                `json:"kept"` // "clear" left a secret in the page
	Retry     *Retry              `json:"retry"`
	// NewPassword says that the refusal is of a form that asks for one.
	NewPassword bool `json:"newPassword"`
	Stale       bool `json:"stale"`   // the page shows only what was chosen before
	Unsent      bool `json:"unsent"`  // "submit" left a person's values to be sent by them
	Loading     bool `json:"loading"` // the document has not loaded
	Leaving     bool `json:"leaving"` // a navigation is under way
	// Absent says that no form of the page sets a password, and Limit is the
	// most characters that an input of a new one takes, or 0 for no limit, and
	// Least the fewest that one asks for.
	Absent bool `json:"absent"`
	Limit  int  `json:"limit"`
	Least  int  `json:"least"`
	// Placed says that a fill was refused once a new password was in an input of
	// the page.
	Placed bool `json:"placed"`
	// Advice is about the options of a fill, for a caller that has them.
	Advice string `json:"advice"`
	Empty  bool   `json:"empty"` // the document has nothing to fill
	Shown  []int  `json:"shown"` // the places of the shown frames
	Index  int    `json:"index"` // the place of this frame, or -1
	Web    bool   `json:"web"`   // the address of this frame is http or https
	// Sites are the origins of the shown frames' addresses, "" for one that is
	// not http or https.
	Sites []string `json:"sites"`
	At    *int     `json:"at"` // the place of the remembered frame while shown, or -1
}

// session is one fill's realm and how far the step in it has come, which decides
// what a failed call means.
type session struct {
	realm Realm // the document being filled
	// top is the realm of the main frame and frame the origin of the document
	// being filled, both only while that is a frame.
	top   Realm
	frame string
	// got is the origin of the frame that got the password, or, with none given,
	// of the one written to last, and "" where that is the page or a frame of
	// its origin.
	got         string
	gotPassword bool
	timeout     time.Duration
	inPage      bool     // the secret may be in the page
	wrote       bool     // the page was sent values to fill
	cleared     bool     // the page confirmed that it cleared it again
	submitted   bool     // the form was submitted
	pressed     bool     // acred may have pressed the submit button, and does not know the outcome
	unheard     bool     // acred pressed the button, and the page has not told since whether the form was held
	said        bool     // the failure already says all it is to say of the page
	filled      []string // the fields of a step that wrote
	revoked     bool     // the browser gave no access to the page
	// page is the origin that the page says it is, and only that of the one open
	// tab, where a list of tabs had one.
	page, only string
	// account is the one picked, and approved when the fill was approved, if it
	// was asked about.
	account  vault.AccountSummary
	approved time.Time
	// passkey is what became of a passkey request or key, naming no account.
	passkey string
	// opened is the origin of the page that this fill opened.
	opened string
	// tab is the address of the tab that was selected, and formless says that the
	// first page had no sign-in form.
	tab      string
	formless bool
}

// reset forgets what the page before was sent and did with it.
func (s *session) reset() {
	s.inPage, s.wrote, s.cleared = false, false, false
	s.submitted, s.pressed, s.filled = false, false, nil
	s.said, s.unheard = false, false
}

// unsure says that the form may have been submitted, or may not.
func (s *session) unsure() bool { return s.pressed || s.unheard }

func (s *session) close() {
	for _, realm := range []Realm{s.realm, s.top} {
		if realm != nil {
			_ = realm.Close()
		}
	}
	s.realm, s.top, s.frame = nil, nil, ""
}

// call runs one operation of the page script within the call deadline.
func (s *session) call(ctx context.Context, op string, args scriptArgs) (scriptReply, error) {
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	var reply scriptReply
	raw, err := s.realm.Call(callCtx, op, args)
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
		if reply.Retry != nil {
			details["retry"] = reply.Retry
		}
		if reply.Advice != "" {
			details["advice"] = reply.Advice
		}
		return reply, &acrederr.Error{Code: reply.Code, Message: reply.Message, Details: details}
	}
	return reply, nil
}

// noAnswer is the failure of a page that did not answer, before leaves says
// what is left in it.
const noAnswer = "the page did not answer, possibly because a dialog is open"

// mayHaveSubmitted is what is said of a press of the button that got no answer.
const mayHaveSubmitted = "the form may have been submitted"

// wasSubmitted is what is said of a form that is known to have been submitted.
const wasSubmitted = "the form was submitted"

// leaves ends a failure's message with whether the form was or may have been
// submitted and, for a page that did not answer or a lost connection, what is
// left in it. Only once the fill has ended, with what clearing it does, is that
// known. A blocked submit says its own.
func (s *session) leaves(err error) error {
	if err == nil || s.said || acrederr.IsCode(err, acrederr.SubmitBlocked) {
		return err
	}
	var became string
	switch {
	case s.unsure():
		became = mayHaveSubmitted
	case s.submitted:
		became = wasSubmitted
	}
	e, coded := errors.AsType[*acrederr.Error](err)
	if !coded {
		if became == "" {
			return err
		}
		return fmt.Errorf("%w; %s", err, became)
	}
	unseen := e.Message == noAnswer || errors.Is(err, ErrLost) // the page cannot be asked
	if became == "" && !unseen {
		return err
	}
	said := *e
	if became != "" {
		said.Message += "; " + became
	}
	if unseen {
		said.Message += "; " + s.left()
	}
	if !s.unsure() {
		said.Details = maps.Clone(e.Details)
		if said.Details == nil {
			said.Details = map[string]any{}
		}
		said.Details["submitted"] = s.submitted
	}
	return &said
}

// left says what the fill has left in the page.
func (s *session) left() string {
	switch {
	case s.cleared:
		return "the secret fields were cleared"
	case s.inPage:
		return "the values may still be in the page"
	}
	return "nothing secret was put in the page"
}

// fail maps the error of a browser call. ErrGone stays in the chain.
func (s *session) fail(ctx context.Context, err error) error {
	if acrederr.IsCode(err, acrederr.NotPermitted) {
		s.revoked = true
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, ErrGone):
		return &acrederr.Error{
			Code:    acrederr.Navigated,
			Message: "the page changed. Try again",
			Details: map[string]any{"submitted": false},
			Err:     err,
		}
	case errors.Is(err, context.DeadlineExceeded):
		details := map[string]any{}
		if !s.unsure() {
			details["submitted"] = s.submitted
		}
		return &acrederr.Error{Code: acrederr.PageUnresponsive, Message: noAnswer, Details: details, Err: err}
	}
	return err
}

// ofAccount adds to err's details which account it is about, for a caller that
// named none or shows several: a message need not say.
func ofAccount(alias string, err error) error {
	refusal := acrederr.Error{Code: "error", Message: err.Error(), Err: err}
	if coded, ok := errors.AsType[*acrederr.Error](err); ok {
		refusal = *coded
	}
	details := map[string]any{"alias": alias}
	maps.Copy(details, refusal.Details)
	refusal.Details = details
	return &refusal
}

// usable refuses an account that an agent may no longer use: one that is turned
// off for agents, is not there, or cannot be read.
func (f *Filler) usable(ctx context.Context, alias string) (vault.AccountSummary, error) {
	account, err := f.Accounts.Lookup(ctx, alias)
	if err != nil {
		return account, err
	}
	return account, refuseDenied(account, false)
}

// withholds returns why an agent that named no account may not be told the name
// of the one picked, or "" if a list would still tell of it. A store that cannot
// be read does not say, so the name stays withheld, and advice says what to do.
// Only the code of that failure is used: its message may name an account.
func (f *Filler) withholds(ctx context.Context, alias, reach string, timeout time.Duration) (why, advice string) {
	// The failure may be that the call ran out.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	_, err := f.usable(ctx, alias)
	switch {
	case err == nil:
		return "", ""
	case acrederr.IsCode(err, acrederr.UnknownAccount), acrederr.IsCode(err, acrederr.NotPermitted):
		return unlisted, ""
	}
	var code string
	for _, c := range []string{acrederr.StoreUnavailable, acrederr.StoreDenied} {
		if acrederr.IsCode(err, c) {
			code = " (" + c + ")"
		}
	}
	return fmt.Sprintf(unread, code), "run acred doctor" + reach
}

// withheld is all an agent is told of a failure once it may not be told the name
// of the account: why, the code, the inputs found, and what the session knows of
// the page and the passkey, with advice that names no account. Nothing else of
// err is kept, its text and cause included, since any of it may name the account.
func (s *session) withheld(err error, why, advice string) error {
	refusal := &acrederr.Error{Code: "error", Details: map[string]any{}}
	if coded, ok := errors.AsType[*acrederr.Error](err); ok {
		refusal.Code = coded.Code
		if found, ok := coded.Details["found"]; ok {
			refusal.Details["found"] = found
		}
	}
	if advice != "" {
		refusal.Details["advice"] = advice
	}
	var became string
	switch {
	case s.passkey != "":
		became = s.passkey
	case refusal.Code == acrederr.SubmitBlocked:
		became = "the browser blocked the submit"
	case s.unsure():
		became = mayHaveSubmitted
	case s.submitted:
		became, refusal.Details["submitted"] = wasSubmitted, true
	case s.wrote:
		became, refusal.Details["submitted"] = "acred did not submit the form", false
	default:
		became, refusal.Details["submitted"] = "nothing was filled or submitted", false
	}
	// A page that has navigated no longer has the values.
	if s.inPage && refusal.Code != acrederr.Navigated {
		became += "; " + s.left()
	}
	refusal.Message = why + "; " + became
	s.said = true
	return refusal
}

// step fills one page. With next it is a later page of a sign-in, on which a
// *noStep says that it is not one to fill.
func (f *Filler) step(ctx context.Context, s *session, opts Options, next *follow) (result Result, err error) {
	s.timeout = f.CallTimeout
	s.reset()
	if s.timeout <= 0 {
		s.timeout = defaultCallTimeout
	}
	if err := f.Browser.CheckScripts(); err != nil {
		return Result{}, err
	}
	// Deferred first, so that it runs after the clearing.
	defer func() { err = s.leaves(err) }()
	submit := len(opts.Only) == 0
	if opts.Submit != nil {
		submit = *opts.Submit
	}

	// A registration under way is waited for, so that the account is read as it
	// left it. One that saves after this wait may still be read before it ends:
	// register refuses if the account then differs.
	if slices.Equal(opts.Only, []string{FieldNewPasskey}) {
		unlock, err := f.Accounts.Store.LockRegistration(ctx)
		if err != nil {
			return Result{}, err
		}
		unlock()
	}

	var account vault.AccountSummary
	defer func() {
		if account.Alias != "" {
			s.account = account
		}
	}()
	targetID := opts.TargetID
	switch {
	case opts.Alias != "":
		if !opts.reaches(opts.Alias) {
			return Result{}, turnedOff(opts.Alias)
		}
		if account, err = f.Accounts.Lookup(ctx, opts.Alias); err != nil {
			return Result{}, err
		}
		if err := refuseDenied(account, opts.Person); err != nil {
			return Result{}, err
		}
		var noForm string
		if opts.opens() && next == nil {
			targetID, noForm, err = f.openTab(ctx, s, account, opts)
		} else {
			targetID, err = f.selectTab(ctx, s, account, targetID, opts)
		}
		if err != nil {
			return Result{}, err
		}
		if noForm != "" {
			return Result{Alias: account.Alias, Target: targetID, Filled: []string{}, NoForm: noForm}, nil
		}
	case targetID == "":
		pages, err := f.pages(ctx, s)
		if err != nil {
			return Result{}, err
		}
		found, err := f.pairs(ctx, pages, opts)
		if err != nil {
			return Result{}, err
		}
		if len(found) != 1 {
			return Result{}, noOnePair(found, pages, opts)
		}
		account, targetID = found[0].account, found[0].ID
	}

	// The frame that the page before was filled in, which is looked at again once
	// the main frame has nothing.
	var held Realm
	if s.top != nil {
		held, s.realm, s.top, s.frame = s.realm, s.top, nil, ""
		defer func() {
			if held != nil && held != s.realm {
				_ = held.Close()
			}
		}()
	}
	if s.realm == nil {
		if s.realm, err = f.open(ctx, s, targetID, opts); err != nil {
			return Result{}, err
		}
	}

	reply, err := s.call(ctx, "origin", scriptArgs{})
	if err != nil {
		return Result{}, err
	}
	s.page = reply.Origin
	// With a target and no alias, only the page can say which accounts fit: a
	// tab target is not among the pages.
	if account.Alias == "" {
		found, err := f.pairs(ctx, []Page{{ID: targetID, URL: reply.Origin}}, opts)
		if err != nil {
			return Result{}, err
		}
		if len(found) != 1 {
			var open []Page
			if len(found) == 0 {
				if open, err = f.pages(ctx, s); err != nil {
					return Result{}, err
				}
			}
			return Result{}, noOnePair(found, open, opts)
		}
		account = found[0].account
	}
	alias := account.Alias
	// The browser's own error page, which has no origin, is no site of anyone's.
	if next != nil && !strings.HasPrefix(reply.Origin, "http") {
		return Result{}, ErrorPage()
	}
	// A sign-in is of one account: the name may be another's since the page before.
	if next != nil && !account.SavedAt.Equal(next.account.SavedAt) {
		return Result{}, vault.ErrReplaced
	}
	// It may have left the site since it was looked at.
	if next == nil && s.opened != "" && !s.fitsOpened(account, reply.Origin) {
		return Result{}, refuseOpened(account, reply.Origin)
	}
	// What an agent may only be let do is asked about once the page is checked.
	if fit := account.Fit(reply.Origin, opts.Person); !fit.Allowed() && (fit != vault.FitAsk || opts.Widen == nil) {
		return Result{}, notOnSite(account, reply.Origin, fit, opts.Reach)
	}
	// A person does not see a later page before it is filled, so one on another
	// origin gets no more than an agent would.
	if next != nil && opts.Person && !slices.Contains(next.origins, reply.Origin) {
		if fit := account.Fit(reply.Origin, false); !fit.Allowed() {
			return Result{}, notOnSite(account, reply.Origin, fit, opts.Reach)
		}
	}
	if err := account.CheckFillable(); err != nil {
		return Result{}, ofAccount(alias, err)
	}
	if slices.Equal(opts.Only, []string{FieldNewPasskey}) {
		return f.register(ctx, s, account, Result{Alias: alias, Target: targetID, Origin: reply.Origin}, opts)
	}
	if slices.Equal(opts.Only, []string{vault.FieldPasskey}) {
		return f.signIn(ctx, s, account, Result{Alias: alias, Target: targetID, Origin: reply.Origin}, opts)
	}
	if opts.Only, err = resolveOnly(account, opts.Only); err != nil {
		return Result{}, err
	}
	if err := checkValues(account, opts.Only); err != nil {
		return Result{}, err
	}
	result = Result{Alias: alias, Target: targetID, Origin: reply.Origin}

	// Every refusal the page can cause comes before a TOTP step is reserved or
	// the secret is read.
	args := scriptArgs{
		Only: opts.Only, Have: account.Fields, Named: scriptFields(account),
		Digits: account.TOTPDigits, Submit: submit, Person: opts.Person,
		Next: next != nil, After: next != nil && next.gaveSecret(),
		Unseen: next == nil && s.unseen(account),
	}
	if args.Digits == 0 {
		args.Digits = totp.DefaultDigits
	}
	reply, err = s.call(ctx, "detect", args)
	// What the main frame has is filled. Only with nothing there, and on a page
	// that is the account's very site, are its frames looked at. Registration
	// is of the main frame alone.
	if err != nil && reply.Empty && account.Fit(result.Origin, false) == vault.FitExact &&
		!slices.Contains(opts.Only, FieldNewPassword) {
		reply, err = f.inFrames(ctx, s, targetID, account, next, args, &held, reply, err)
	}
	// A person can press what acred cannot choose, so theirs is filled all the
	// same and left to them.
	if opts.Person && submit && acrederr.IsCode(err, acrederr.NoSubmitControl) {
		submit, args.Submit = false, false
		reply, err = s.call(ctx, "detect", args)
	}
	if err != nil {
		if next != nil {
			err = next.refused(reply, err)
		} else {
			s.formless = reply.Empty
		}
		return Result{}, err
	}
	if next != nil {
		if err := next.judge(reply); err != nil {
			return Result{}, err
		}
	}
	result.Filled = reply.Filled
	if reply.More {
		submit, args.Submit = false, false
	}
	// A sign-in page may show a field the account has no value for.
	if err := checkValues(account, result.Filled); err != nil {
		return Result{}, err
	}
	// The person is asked once nothing else can refuse the fill, and before a
	// TOTP step is reserved, a command runs, or the secret is read.
	var asked bool
	if asked, account, err = consent(ctx, account, result.Origin, s.frame, opts); err != nil {
		return Result{}, err
	}
	if asked {
		s.approved = time.Now()
	}
	call, writing := ctx, false
	ctx, cancel := beforeWriting(call, asked, opts)
	defer cancel()
	if next != nil {
		ctx, cancel = context.WithDeadline(ctx, next.end)
		defer cancel()
	}
	prepared := ctx
	// Whatever failed once the time was up, the time is why.
	defer func() {
		if err != nil && !writing && call.Err() == nil && errors.Is(prepared.Err(), context.DeadlineExceeded) {
			result, err = Result{}, OutOfTime(account)
		}
	}()
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := s.call(ctx, "check", args); err != nil || s.top == nil {
			return err
		}
		return s.stillShown(ctx)
	}
	if asked {
		// The page may have left while the person was asked.
		if err := check(); err != nil {
			return Result{}, err
		}
	}
	// Whether a field being filled takes the account's value of that name.
	filling := func(name string) bool {
		return slices.ContainsFunc(result.Filled, func(field string) bool { return valueOf(field) == name })
	}

	var secret *vault.Account
	// Only the commands of the fields being filled run.
	value := func(field, stored, command string) (string, error) {
		switch {
		case !filling(field):
			return "", nil
		case command == "":
			return stored, nil
		}
		return f.Accounts.RunCommand(ctx, *secret, field)
	}
	reveal := func() error {
		account, err := f.Accounts.Reveal(ctx, account)
		if err != nil {
			return ofAccount(alias, err)
		}
		secret = &account
		for i, field := range args.Named {
			if field.Secret && filling(field.Name) {
				args.Named[i].Value = account.SecretValues[field.Name]
			}
		}
		if args.Username, err = value(vault.FieldUsername, secret.Username, secret.UsernameCommand); err != nil {
			return err
		}
		args.Password, err = value(vault.FieldPassword, secret.Password, secret.PasswordCommand)
		return err
	}

	var reservation *totp.Reservation
	if filling(vault.FieldTOTP) {
		// With other fields, their commands run first, so that one that fails
		// spends no code.
		if len(result.Filled) > 1 {
			if err := reveal(); err != nil {
				return Result{}, err
			}
			// Nor does a page that left while they ran.
			if err := check(); err != nil {
				return Result{}, err
			}
		}
		within := totp.MaxWait
		if asked && !opts.Deadline.IsZero() {
			// The answer used up part of the call.
			within = max(min(within, time.Until(opts.Deadline)), 0)
		}
		if next != nil {
			// Nor is a turn that comes after the sign-in has to have ended.
			within = max(min(within, time.Until(next.end)), 0)
		}
		if reservation, err = f.Queue.ReserveWithin(alias, account.TOTPPeriod, within); err != nil {
			// A turn that the answer left no time for.
			if within < totp.MaxWait && acrederr.IsCode(err, acrederr.TOTPBusy) {
				err = OutOfTime(account)
			}
			return Result{}, err
		}
		if err := reservation.Wait(ctx); err != nil {
			return Result{}, err
		}
		if err := check(); err != nil {
			return Result{}, err
		}
		// A secret read before the turn was taken may be of an account renamed
		// since, whose new name would be given the same turn.
		if secret != nil {
			if _, err := f.Accounts.Reveal(ctx, account); err != nil {
				return Result{}, err
			}
		}
	}
	if secret == nil {
		if err := reveal(); err != nil {
			return Result{}, err
		}
	}
	switch {
	case reservation == nil:
	case secret.TOTPCommand != "":
		// The command prints the current code; the reserved step has begun.
		if args.Code, err = f.Accounts.RunTOTPCommand(ctx, *secret, args.Digits); err != nil {
			return Result{}, err
		}
	default:
		args.Code = secret.TOTP.CodeAt(reservation.Step)
	}
	// The last point at which an agent's fill is refused for an account that
	// changed: commands may have run since it was read. Its name may be another
	// account's by now, so the time it was saved is compared too. A change from
	// here on does not stop the fill.
	if !opts.Person {
		now, err := f.usable(ctx, alias)
		if err == nil && !now.SavedAt.Equal(account.SavedAt) {
			err = vault.ErrReplaced
		}
		if err != nil {
			return Result{}, err
		}
	}
	// Every wait of the step is behind this, so a frame is looked at here, the
	// last thing before the write: the page around it may have hidden it since.
	if s.top != nil {
		if err := check(); err != nil {
			return Result{}, err
		}
	}
	// Nothing is sent to the page once the time is up or the caller is gone, so
	// this comes before the defer that clears it. What began in time may finish,
	// since a half-filled page helps nobody.
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	hasSecret := args.Code != "" || args.Password != "" ||
		slices.ContainsFunc(args.Named, func(f scriptField) bool { return f.Secret && f.Value != "" })

	// A fill that did not end, by a refusal, a script error, a deadline, or a
	// caller giving up, must not leave the secret behind, whether or not it was
	// to submit. The page script clears only what this fill wrote. The exception
	// is a page that stops answering in a fill that is to submit: it may still be
	// signing in, and is left alone.
	s.inPage = hasSecret
	defer func() {
		unanswered := acrederr.IsCode(err, acrederr.PageUnresponsive)
		if err != nil && s.inPage && !(unanswered && submit) {
			if next != nil {
				s.timeout = min(s.timeout, lateCall)
			}
			reply, clearErr := s.call(context.WithoutCancel(ctx), "clear", scriptArgs{Tell: true, Unanswered: unanswered})
			s.cleared = clearErr == nil && !reply.Kept
		}
	}()

	ctx, writing, s.wrote, s.filled = call, true, true, result.Filled
	s.gave(args.Password != "")
	reply, err = s.call(ctx, "fill", args)
	if err != nil {
		return Result{}, err
	}
	s.submitted = reply.Submitted
	result.Submitted = reply.Submitted
	// A person's form that was not sent is left to them, with its values.
	left := func() (Result, error) {
		s.submitted, result.Submitted = false, false
		if opts.Person {
			// The values are in the page whether or not the cursor moves.
			_, _ = s.call(ctx, "focus", scriptArgs{})
		}
		return result, nil
	}
	if !submit {
		if !result.Submitted {
			return left()
		}
		return result, nil
	}

	// From here on the document holds the values, so losing it is success.
	args = scriptArgs{}
	result.Submitted = true
	// A page that submitted by itself is known to have.
	s.pressed = !s.submitted
	args.Person = opts.Person
	reply, err = s.call(ctx, "submit", args)
	// An answer tells: a refusal comes before the click.
	if err == nil || reply.Code != "" {
		s.pressed = false
	}
	if err != nil {
		return submittedOr(result, err)
	}
	if reply.Unsent {
		return left()
	}
	// The browser or a dialog may still hold a form that acred submits.
	s.unheard = !s.submitted
	s.submitted = true
	if !hasSecret {
		s.timeout = min(s.timeout, blockCheckTimeout)
	}
	// A later page that takes its time is waited for, as long as the sign-in has.
	var patient time.Time
	if next != nil {
		patient = next.end
	}
	reply, err = f.awaitSubmit(ctx, s, patient)
	// The page tells by its answer, or by having gone.
	if err == nil || reply.Code != "" || errors.Is(err, ErrGone) {
		s.unheard = false
	}
	if err != nil {
		// A later page whose submit was blocked got nothing, and does not count.
		if next != nil && acrederr.IsCode(err, acrederr.SubmitBlocked) {
			if opts.Person && reply.Kept {
				return left()
			}
			s.submitted = false
			return Result{}, err
		}
		// Without a secret only a blocked submit matters: a page that cannot
		// answer, as with a dialog open, was still submitted. A lost connection
		// says nothing of the page, so it is not that.
		if !hasSecret && !acrederr.IsCode(err, acrederr.SubmitBlocked) && !errors.Is(err, ErrLost) {
			s.unheard = false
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
// Until patient, a page that does not answer is asked again.
func (f *Filler) awaitSubmit(ctx context.Context, s *session, patient time.Time) (scriptReply, error) {
	wait := f.SubmitWait
	if wait <= 0 {
		wait = defaultSubmitWait
	}
	deadline := time.Now().Add(wait)
	for {
		reply, err := s.call(ctx, "left", scriptArgs{})
		// Over CDP the browser holds the call while a server takes its time.
		held := acrederr.IsCode(err, acrederr.PageUnresponsive) && time.Now().Before(patient)
		if !held && (err != nil || reply.Left) {
			return reply, err
		}
		if !held && time.Now().After(deadline) {
			return s.call(ctx, "clear", scriptArgs{})
		}
		select {
		case <-ctx.Done():
			return scriptReply{}, ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

// checkValues refuses a field the account has no value for.
func checkValues(account vault.AccountSummary, fields []string) error {
	for _, field := range fields {
		if !slices.Contains(account.Fields, valueOf(field)) {
			missing := valueOf(field)
			if missing == vault.FieldTOTP {
				missing = "TOTP secret"
			}
			return &acrederr.Error{
				Code:    acrederr.NoValue,
				Message: "this account has no " + missing,
				Details: map[string]any{"alias": account.Alias, "field": field},
			}
		}
	}
	return nil
}

// pair is a tab and a saved account that fits it.
type pair struct {
	Alias   string `json:"alias"`
	ID      string `json:"id"`
	URL     string `json:"url"`
	account vault.AccountSummary
}

// pairs matches every tab with every saved account that the client may fill,
// reading metadata alone, and returns those that fit best: the very sites, else
// the website, else for an agent what it may be let do, and else what it is
// told of.
func (f *Filler) pairs(ctx context.Context, tabs []Page, opts Options) ([]pair, error) {
	// One that cannot be read may have any site, so it might fit a tab too.
	listing, err := f.Accounts.ListOf(ctx, "", opts.reaches)
	if err != nil {
		return nil, err
	}
	accounts, err := listing.Whole()
	if err != nil {
		return nil, err
	}
	var pairs []pair
	best := vault.FitNone
	for _, p := range tabs {
		o, err := origin.Normalize(p.URL)
		if err != nil {
			continue
		}
		for _, account := range accounts {
			fit := account.Fit(o, opts.Person)
			if fit == vault.FitNone || fit > best || refuseDenied(account, opts.Person) != nil {
				continue
			}
			if fit < best {
				pairs, best = nil, fit
			}
			pairs = append(pairs, pair{Alias: account.Alias, ID: p.ID, URL: opts.address(p.URL), account: account})
		}
	}
	return pairs, nil
}

// noOnePair refuses a fill without an alias: for no pair it lists the open
// tabs, and for several it lists the pairs.
func noOnePair(pairs []pair, open []Page, opts Options) error {
	if len(pairs) == 0 {
		return &acrederr.Error{
			Code:    acrederr.NoMatchingAccount,
			Message: "no saved account may be filled on the tab",
			Details: map[string]any{"candidates": candidates(open, opts)},
		}
	}
	return &acrederr.Error{
		Code:    acrederr.AmbiguousAccount,
		Message: "more than one pair of tab and account matches; pass an account name, a target ID, or both",
		Details: map[string]any{"candidates": pairs},
	}
}

// selectTab returns targetID, or the ID of the one page that fits the account
// best, as pairs has it. Browser focus plays no part.
func (f *Filler) selectTab(
	ctx context.Context, s *session, account vault.AccountSummary, targetID string, opts Options,
) (string, error) {
	if targetID != "" {
		return targetID, nil
	}
	pages, err := f.pages(ctx, s)
	if err != nil {
		return "", err
	}
	var matches []Page
	best := vault.FitNone
	for _, p := range pages {
		o, err := origin.Normalize(p.URL)
		if err != nil {
			continue
		}
		fit := account.Fit(o, opts.Person)
		if fit == vault.FitNone || fit > best {
			continue
		}
		if fit < best {
			matches, best = nil, fit
		}
		matches = append(matches, p)
	}
	switch len(matches) {
	case 1:
		s.tab = matches[0].URL
		return matches[0].ID, nil
	case 0:
		if err := f.permitted(ctx, s, account.AgentSites()); err != nil {
			return "", err
		}
		return "", noMatchingTab(fmt.Sprintf("no tab is on a site of account %q", account.Alias), pages, opts)
	}
	return "", &acrederr.Error{
		Code:    acrederr.AmbiguousTab,
		Message: fmt.Sprintf("%d tabs are on a site of account %q; pass a target ID", len(matches), account.Alias),
		Details: map[string]any{"candidates": candidates(matches, opts)},
	}
}

// permitted refuses a browser that could not have listed a tab of the origins.
func (f *Filler) permitted(ctx context.Context, s *session, origins []string) error {
	access, ok := f.Browser.(Access)
	if !ok {
		return nil
	}
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if err := access.Permitted(callCtx, origins); err != nil {
		// The tab that was listed alone is then of another site than was meant.
		s.only = ""
		return s.fail(ctx, err)
	}
	return nil
}

// pages lists the tabs without what no client may be shown, which also leaves
// an origin to match where an address cannot be parsed.
func (f *Filler) pages(ctx context.Context, s *session) ([]Page, error) {
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	pages, err := f.Browser.Pages(callCtx)
	if err != nil {
		return nil, s.fail(ctx, err)
	}
	shown := make([]Page, len(pages))
	for i, p := range pages {
		shown[i] = Page{ID: p.ID, URL: PersonURL(p.URL)}
	}
	if len(shown) == 1 {
		s.only, _ = origin.Normalize(shown[0].URL)
	}
	return shown, nil
}

// open opens a realm, adding the open pages to a no_matching_tab refusal.
func (f *Filler) open(ctx context.Context, s *session, targetID string, opts Options) (Realm, error) {
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	realm, err := f.Browser.Open(callCtx, targetID)
	switch {
	case acrederr.IsCode(err, acrederr.NoMatchingTab):
		pages, listErr := f.pages(ctx, s)
		if listErr != nil {
			return nil, listErr
		}
		return nil, noMatchingTab(err.Error(), pages, opts)
	case err != nil:
		return nil, s.fail(ctx, err)
	}
	return realm, nil
}

func noMatchingTab(message string, pages []Page, opts Options) error {
	return &acrederr.Error{
		Code:    acrederr.NoMatchingTab,
		Message: message,
		Details: map[string]any{"candidates": candidates(pages, opts)},
	}
}

// candidates returns pages as a refusal may list them to the client.
func candidates(pages []Page, opts Options) []Page {
	listed := make([]Page, len(pages))
	for i, p := range pages {
		listed[i] = Page{ID: p.ID, URL: opts.address(p.URL)}
	}
	return listed
}

// PersonURL returns a tab's address as a person may be shown it. Of an http or
// https URL it keeps the scheme, the host, and the path, and drops the query,
// fragment, and user info, where a form submitted by GET leaves a password or
// code. Any other kind, such as view-source or data, may hold a secret anywhere
// after its scheme, so only the scheme is kept.
func PersonURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		// A page can give its path a bad escape. Its origin still stands.
		scheme, rest, _ := strings.Cut(raw, "://")
		host, _, _ := strings.Cut(rest, "/")
		u, err = url.Parse(scheme + "://" + host)
	}
	switch {
	case err != nil || u.Scheme == "":
		return ""
	case u.Scheme == "http" || u.Scheme == "https":
		return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path, RawPath: u.RawPath}).String()
	}
	return u.Scheme + ":"
}

// AgentURL returns a tab's address as an agent may be shown it: what a person
// may, with only the start of the path.
func AgentURL(raw string) string {
	shown := PersonURL(raw)
	u, err := url.Parse(shown)
	if err != nil || u.Host == "" {
		return shown
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String() + shortPath(u.Path)
}

// A page chooses its own path with history.pushState, so only this much of it
// is shown: enough to tell /login from /signup, too little for a sentence.
const (
	pathWords  = 3
	wordLength = 16
)

// shortPath returns path, or its start followed by "…". A word is a run of ASCII
// letters and digits, and one of "/-_." may follow it.
func shortPath(path string) string {
	words, length, separated := 0, 0, false
	for i, c := range path {
		switch {
		case (c == '/' || c == '-' || c == '_' || c == '.') && !separated:
			length, separated = 0, true
			continue
		case 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9':
			if length == 0 {
				words++
			}
			length, separated = length+1, false
			if words <= pathWords && length <= wordLength {
				continue
			}
		}
		return path[:i] + "…"
	}
	return path
}
