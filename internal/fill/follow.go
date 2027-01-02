package fill

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/vault"
)

// Why a sign-in that was followed through its pages ended, in Result.Ended.
const (
	// EndedDone is nothing left for the account to give, or no further step.
	EndedDone = "done"
	// EndedAskedAgain is a page that asks for a password, code, or secret field
	// that was submitted already, which was probably refused.
	EndedAskedAgain = "asked_again"
	// EndedOtherSite is a page that is not the account's.
	EndedOtherSite = "other_site"
	// EndedUnclear is a page where acred would have to choose between fields.
	EndedUnclear = "unclear"
	// EndedNoAccess is a page the extension has no access to.
	EndedNoAccess = "no_access"
	// EndedOutOfTime is a sign-in that did not finish within followTime.
	EndedOutOfTime = "out_of_time"
	// EndedNotSubmitted is a step left to the person to submit.
	EndedNotSubmitted = "not_submitted"
	// EndedFailed is any other refusal of a later step, in Result.Refusal.
	EndedFailed = "failed"
)

const (
	// followTime is how long after a call began a later step may still begin to
	// write, within the 60 seconds that MCP clients wait.
	followTime = 55 * time.Second
	// defaultLookWait is how long after a page has loaded a next step is looked
	// for.
	defaultLookWait = 5 * time.Second
	// finishTime and lateCall are what a step that began to write by followTime
	// has to finish, and to clear after, within those 60 seconds.
	finishTime = 3 * time.Second
	lateCall   = 2 * time.Second
)

// Refusal is what refused a later step of a sign-in. It never holds a secret.
type Refusal struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Details holds submitted, as a failure's does: whether that page's form was
	// sent. It is left out where that cannot be told.
	Details map[string]any `json:"details,omitempty"`
	// Filled are the fields written to a page whose submit got no answer: they
	// may have been sent.
	Filled []string `json:"filled,omitempty"`
}

// lookFirst is the advice where a password or code may have reached the site.
const lookFirst = "look at the page before another try, which could lock the account"

// errShowsError is in the chain of ErrorPage.
var errShowsError = errors.New("error page")

// ErrorPage is the refusal of a tab that shows the browser's own error page. It
// says nothing of what was sent: a sign-in that submitted adds that.
func ErrorPage() error {
	return &acrederr.Error{
		Code:    acrederr.Navigated,
		Message: "the browser shows no page of the site, as after a lost connection",
		Err:     errShowsError,
	}
}

// Ending says how a followed sign-in ended and what to do about it, in a phrase
// to put after what was filled, or "" where that says it all.
func (r Result) Ending() string {
	switch r.Ended {
	case EndedAskedAgain:
		what := r.AskedFor
		if what == vault.FieldTOTP {
			what = "code"
		}
		return "the site asked for the " + what + " again and may have refused it; " + lookFirst
	case EndedOtherSite:
		return "the next page is not on the account's site and got nothing"
	case EndedUnclear:
		return "acred cannot tell which field of the next page to fill; finish the sign-in on the page"
	case EndedNoAccess:
		return "acred has no access to what the browser shows now, which may be the next page or a lost connection; " +
			lookFirst + "; for acred to go on, allow the site in the extension"
	case EndedOutOfTime:
		if slices.ContainsFunc(r.Filled, func(f string) bool { return f != vault.FieldUsername }) {
			return "the time ran out before the sign-in ended; " + lookFirst
		}
		return "the time ran out before the sign-in ended; fill again"
	case EndedNotSubmitted:
		return "the form was not submitted; finish it in the browser"
	case EndedFailed:
		page := "on the next page"
		if len(r.Refusal.Filled) > 0 {
			page += ", filling " + strings.Join(r.Refusal.Filled, ", ")
		}
		return page + ": " + r.Refusal.Message
	}
	return ""
}

// follow is how far a sign-in has come, for a step after the first.
type follow struct {
	account vault.AccountSummary
	given   []string  // the fields that were filled
	origins []string  // where they were filled
	end     time.Time // no write begins after it
	// waitLoad says that a frame that has not loaded is still waited for.
	waitLoad bool
}

// more reports whether the account has something left that a further page could
// ask for. A username alone is not looked for once a secret was given.
func (n *follow) more() bool {
	left := func(name string) bool {
		return slices.Contains(n.account.Fields, name) && !slices.Contains(n.given, name)
	}
	has := func(name string) bool { return slices.Contains(n.account.Fields, name) }
	if !has(vault.FieldPassword) && !has(vault.FieldTOTP) {
		return left(vault.FieldUsername)
	}
	return left(vault.FieldPassword) || left(vault.FieldTOTP)
}

func (n *follow) secret(field string) bool {
	return field == vault.FieldPassword || field == vault.FieldTOTP ||
		slices.Contains(n.account.SecretFields, field)
}

func (n *follow) gaveSecret() bool { return slices.ContainsFunc(n.given, n.secret) }

// noStep is a page that a later step does not fill.
type noStep struct {
	ended    string
	askedFor string
	// wait says that the page may yet change, and ended is why only once it has
	// not.
	wait bool
	// loading says that a frame has yet to load: the wait for a next page starts
	// once it has.
	loading bool
}

func (e *noStep) Error() string { return "no next step: " + e.ended }

// judge says whether the fields a page shows are a next step: they are not if
// the page still shows what was submitted, or asks for nothing new, and asking
// for a secret again ends the sign-in.
func (n *follow) judge(reply scriptReply) error {
	again := ""
	if i := slices.IndexFunc(reply.Filled, func(f string) bool { return n.secret(f) && slices.Contains(n.given, f) }); i >= 0 {
		again = reply.Filled[i]
	}
	// A new secret has to be asked for once one was given: a newsletter form is
	// not the next step of a sign-in.
	fresh := slices.ContainsFunc(reply.Filled, func(f string) bool {
		return !slices.Contains(n.given, f) && (!n.gaveSecret() || n.secret(f))
	})
	switch {
	case again != "":
		// A page may show the form for a moment before it goes on.
		return &noStep{ended: EndedAskedAgain, askedFor: again, wait: true}
	case reply.Stale || !fresh:
		return &noStep{ended: EndedDone, wait: true}
	}
	return nil
}

// refused is judge for a page that detection refused.
func (n *follow) refused(reply scriptReply, err error) error {
	switch {
	case reply.NewPassword:
		// A password is never typed into a change or sign-up form that follows.
		return &noStep{ended: EndedDone}
	case acrederr.IsCode(err, acrederr.NoField):
		return &noStep{ended: EndedDone, wait: true}
	case acrederr.IsCode(err, acrederr.AmbiguousField):
		return &noStep{ended: EndedUnclear, wait: true}
	}
	return err
}

// Follows reports whether a fill of opts is followed through the pages of a
// sign-in: one without Only that submits.
func (o Options) Follows() bool { return len(o.Only) == 0 && (o.Submit == nil || *o.Submit) }

// Fill fills an account's values into one tab and, unless told not to, submits.
// A sign-in is followed through the pages after it: see docs/design.md.
func (f *Filler) Fill(ctx context.Context, opts Options) (result Result, err error) {
	start := time.Now()
	s := &session{}
	defer s.close()
	// The record is of one sign-in, on the site of its first page.
	var first string
	var sent []string
	give := func(fields []string) {
		for _, field := range fields {
			if !slices.Contains(sent, field) {
				sent = append(sent, field)
			}
		}
	}
	if opts.Found != nil {
		target := opts.TargetID
		defer func() {
			page := first
			if page == "" {
				page = s.page
			}
			if page == "" && target == "" {
				page = s.only
			}
			// The page that the call ended on.
			if s.submitted || s.unsure() {
				give(s.filled)
			}
			opts.Found(s.account.Alias, page, s.got, sent)
		}()
	}
	// Deferred first, so that it says what the withholding below left.
	defer func() {
		if err == nil {
			result.Frame = s.got
		}
		result.Advice = result.Ending()
	}()
	// The shortcut and the menu name no account, so a refusal says which. An
	// agent that named none is not told of one that was turned off for agents, or
	// removed or renamed, since it was picked: no list would tell it. That holds
	// for the result too, and for what refused a later page.
	named := opts.Alias != ""
	defer func() {
		if named || s.account.Alias == "" {
			return
		}
		var why, advice string
		if !opts.Person {
			why, advice = f.withholds(ctx, s.account.Alias, opts.Reach, s.timeout)
		}
		_, coded := errors.AsType[*acrederr.Error](err)
		switch {
		case why != "" && err == nil:
			result.Alias, result.AliasWithheld = "", why
			if r := result.Refusal; r != nil {
				said := &acrederr.Error{}
				errors.As(s.withheld(&acrederr.Error{Code: r.Code}, why, advice), &said)
				r.Message, r.Details = said.Message, nil
				if submitted, ok := said.Details["submitted"]; ok {
					r.Details = map[string]any{"submitted": submitted}
				}
			}
		case why != "":
			err = s.withheld(err, why, advice)
		case coded:
			err = ofAccount(s.account.Alias, err)
		}
	}()
	result, err = f.step(ctx, s, opts, nil)
	if err != nil && f.formElsewhere(s, opts) {
		s.close()
		result, err = f.step(ctx, s, opts, nil)
	}
	first = s.page
	if err != nil || !opts.Follows() || result.Passkey != nil || result.NoForm != "" {
		return result, err
	}
	result.Steps, result.Ended = 1, EndedDone
	if !result.Submitted {
		result.Ended = EndedNotSubmitted
		return result, nil
	}
	give(result.Filled)

	next := &follow{
		account: s.account, given: slices.Clone(result.Filled), origins: []string{result.Origin},
		end: opts.Deadline,
	}
	switch {
	case opts.Person && !s.approved.IsZero():
		next.end = s.approved.Add(followTime)
	case next.end.IsZero():
		next.end = start.Add(followTime)
	}
	opts.Alias, opts.TargetID = result.Alias, result.Target
	for result.Ended == EndedDone && next.more() {
		step, err := f.await(ctx, s, opts, next)
		if err != nil {
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
			end(&result, s, next, err)
		}
		// What a step that failed after it was submitted filled counts too.
		if err != nil {
			if !s.submitted {
				break
			}
			step = Result{Filled: s.filled, Submitted: true}
		}
		if step.Filled == nil {
			break
		}
		result.Steps++
		result.Submitted = step.Submitted
		if step.Submitted {
			give(step.Filled)
		}
		for _, field := range step.Filled {
			if !slices.Contains(result.Filled, field) {
				result.Filled = append(result.Filled, field)
			}
		}
		next.given, next.account = result.Filled, s.account
		next.origins = append(next.origins, step.Origin)
		if err == nil && !step.Submitted {
			result.Ended = EndedNotSubmitted
		}
	}
	// Nothing is looked for after a code with which all was given, but its page
	// is waited for: a connection lost on the way is no sign-in.
	if result.Ended == EndedDone && !next.more() && slices.Contains(result.Filled, vault.FieldTOTP) {
		if err := f.arrive(ctx, s, opts, next); err != nil {
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
			end(&result, s, next, err)
		}
	}
	return result, nil
}

// arrive waits for a navigation that is under way, and refuses where it ends on
// no page of a site, or on one that acred has no access to.
func (f *Filler) arrive(ctx context.Context, s *session, opts Options, next *follow) error {
	bounded, cancel := context.WithDeadline(ctx, next.end)
	defer cancel()
	s.reset()
	seen := time.Now()
	for {
		var reply scriptReply
		var err error
		if s.realm == nil {
			s.realm, err = f.open(bounded, s, opts.TargetID, opts)
		}
		if err == nil {
			reply, err = s.call(bounded, "ready", scriptArgs{})
		}
		if err == nil && !reply.Leaving {
			if reply, err = s.call(bounded, "origin", scriptArgs{}); err == nil {
				if !strings.HasPrefix(reply.Origin, "http") {
					return ErrorPage()
				}
				// With a frame that was filled gone, the page around it says
				// nothing of what came of it.
				if s.top == nil {
					next.waitLoad = time.Since(seen) < defaultLookWait
					err = f.frameFilled(bounded, s, opts.TargetID, next.account, next)
				}
				if err == nil || !errors.Is(err, errLoading) {
					return err
				}
			}
		}
		switch {
		case bounded.Err() != nil:
			return &noStep{ended: EndedOutOfTime}
		case s.revoked:
			return err
		// A tab that was closed has nothing to show.
		case acrederr.IsCode(err, acrederr.NoMatchingTab):
			return nil
		case errors.Is(err, ErrGone):
			s.drop()
		case errors.Is(err, errLoading):
		case err != nil && !acrederr.IsCode(err, acrederr.PageUnresponsive) && time.Since(seen) > defaultLookWait:
			return err
		}
		select {
		case <-bounded.Done():
			return &noStep{ended: EndedOutOfTime}
		case <-time.After(pollInterval):
		}
	}
}

// end records why err ended a sign-in that had submitted a step.
func end(result *Result, s *session, next *follow, err error) {
	var none *noStep
	// Why it failed matters less than that a secret may have been sent.
	unsure := s.pressed && !s.submitted
	switch {
	case errors.As(err, &none):
		result.Ended, result.AskedFor = none.ended, none.askedFor
	case acrederr.IsCode(err, acrederr.SubmitBlocked):
		result.Ended = EndedFailed
		result.Refusal = &Refusal{
			Code: acrederr.SubmitBlocked, Message: err.Error() + "; it was not submitted",
			Details: map[string]any{"submitted": false},
		}
	case s.revoked && !unsure:
		result.Ended = EndedNoAccess
	case acrederr.IsCode(err, acrederr.OriginNotAllowed) && !unsure:
		result.Ended = EndedOtherSite
	case !unsure && (acrederr.IsCode(err, acrederr.OutOfTime) || !time.Now().Before(next.end)):
		result.Ended = EndedOutOfTime
	default:
		result.Ended = EndedFailed
		result.Refusal = &Refusal{Code: "error", Message: err.Error()}
		if errors.Is(err, errShowsError) {
			result.Refusal.Message += "; what was submitted may have arrived; " + lookFirst
		}
		if e, ok := errors.AsType[*acrederr.Error](err); ok {
			result.Refusal.Code = e.Code
			if submitted, ok := e.Details["submitted"]; ok {
				result.Refusal.Details = map[string]any{"submitted": submitted}
			}
		}
		if unsure || s.unheard {
			s.submitted = false // so that the page is not counted
			result.Refusal.Filled = s.filled
		}
	}
}

// await looks for the next step of a sign-in on the tab and does it. It waits
// for a page that is loading, then for lookWait, while the page may still
// change into one.
func (f *Filler) await(ctx context.Context, s *session, opts Options, next *follow) (Result, error) {
	look := f.LookWait
	if look <= 0 {
		look = defaultLookWait
	}
	// A call that began in time may finish, and no longer.
	bounded, cancel := context.WithDeadline(ctx, next.end.Add(finishTime))
	defer cancel()
	// When the document was first seen, and until when it is looked at.
	var seen, until time.Time
	var last error = &noStep{ended: EndedDone}
	pause := func() error {
		select {
		case <-bounded.Done():
			return bounded.Err()
		case <-time.After(pollInterval):
			return nil
		}
	}
	// A browser may hold its calls while a server takes its time, as it does
	// while a dialog is open: only the first is waited out.
	held := func(err error) bool {
		return acrederr.IsCode(err, acrederr.PageUnresponsive) && time.Since(seen) < 3*look
	}
	gone := func() {
		s.drop()
		seen, until = time.Time{}, time.Time{}
	}
	s.reset()
	for {
		if !time.Now().Before(next.end) {
			return Result{}, &noStep{ended: EndedOutOfTime}
		}
		if seen.IsZero() {
			seen = time.Now()
		}
		var ready scriptReply
		var err error
		if s.realm == nil {
			s.realm, err = f.open(bounded, s, opts.TargetID, opts)
		}
		if err == nil {
			ready, err = s.call(bounded, "ready", scriptArgs{})
		}
		switch {
		case err == nil:
		case s.revoked || bounded.Err() != nil || errors.Is(err, ErrLost):
			return Result{}, err
		case acrederr.IsCode(err, acrederr.NoMatchingTab):
			return Result{}, last
		default:
			// A document that is being replaced, which cannot be opened for a
			// moment either.
			if !errors.Is(err, ErrGone) && !held(err) && time.Since(seen) > look {
				return Result{}, err
			}
			if errors.Is(err, ErrGone) {
				gone()
			}
			if err := pause(); err != nil {
				return Result{}, err
			}
			continue
		}
		// A page whose navigation is under way is not looked at. One that only
		// has something left to load is, after a while.
		if ready.Leaving || ready.Loading && time.Since(seen) < look {
			until = time.Time{}
			if err := pause(); err != nil {
				return Result{}, err
			}
			continue
		}
		if until.IsZero() {
			until = time.Now().Add(look)
		}
		next.waitLoad = time.Since(seen) < look
		step, err := f.step(bounded, s, opts, next)
		var none *noStep
		switch {
		case err == nil:
			return step, nil
		case errors.As(err, &none) && none.loading:
			until = time.Time{}
		case errors.As(err, &none) && none.wait:
			last = none
		case errors.Is(err, ErrGone) && !s.wrote:
			gone()
		case held(err) && !s.wrote:
			until = time.Time{}
		default:
			return Result{}, err
		}
		if !time.Now().Before(until) && !until.IsZero() {
			return Result{}, last
		}
		if err := pause(); err != nil {
			return Result{}, err
		}
	}
}
