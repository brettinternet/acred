package fill

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/vault"
)

// Opener is a Browser that can open a page in a new tab.
type Opener interface {
	NewTab(ctx context.Context, address string) (pageID string, err error)
}

// Started is a Browser that was started on a page for this fill. StartedOn is
// that page, or "".
type Started interface{ StartedOn() string }

const (
	// loadWait is how long a page that was opened is given to load.
	loadWait = 30 * time.Second
	// formWait is how long after it has loaded a sign-in form is looked for.
	formWait = 10 * time.Second
	// startedWait is how long a browser that was started is given to list the
	// page it was started on, before another tab of the account is taken.
	startedWait = 5 * time.Second
)

// opens reports whether a fill of opts may open the account's page, or is of a
// tab that was opened on it: a person's sign-in with a named account.
func (o Options) opens() bool {
	return o.Person && o.Alias != "" && len(o.Only) == 0 &&
		(o.Open && o.TargetID == "" || o.Opened && o.TargetID != "")
}

// formElsewhere reports whether the account's page is to be opened after a step
// that found no sign-in form in the one tab of the account: one that is kept,
// since the root may be no better, and that the tab does not show already.
func (f *Filler) formElsewhere(s *session, opts Options) bool {
	page := s.account.SavedPage()
	if _, ok := f.Browser.(Opener); !ok || !s.formless || !opts.opens() || s.opened != "" || page == "" {
		return false
	}
	shown, err := vault.PageURL(s.tab)
	return err == nil && shown != page
}

// openTab is selectTab for a fill that may open the account's page. noForm is
// the host of a page that was opened and showed no sign-in form.
func (f *Filler) openTab(
	ctx context.Context, s *session, account vault.AccountSummary, opts Options,
) (targetID, noForm string, err error) {
	var page string
	if started, ok := f.Browser.(Started); ok {
		page = started.StartedOn()
	}
	if opts.Opened {
		if page = account.OpenURL(); page == "" {
			return "", "", vault.ErrReplaced
		}
		targetID, s.only = opts.TargetID, ""
	} else if page != "" {
		AtStage(ctx, StageOpening, hostOf(page))
		if targetID, err = f.startedTab(ctx, s, account, page, opts); err != nil {
			return "", "", err
		}
		s.only = ""
	} else {
		opener, ok := f.Browser.(Opener)
		if !s.formless {
			targetID, err = f.selectTab(ctx, s, account, "", opts)
			if !acrederr.IsCode(err, acrederr.NoMatchingTab) || !ok || account.OpenURL() == "" {
				return targetID, "", err
			}
		}
		page = account.OpenURL()
		// The one tab that was open, if any, is not what this fill is about.
		s.only = ""
		callCtx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		// Before the call: one that is cancelled may still open the tab.
		AtStage(ctx, StageOpening, hostOf(page))
		if targetID, err = opener.NewTab(callCtx, page); err != nil {
			return "", "", s.fail(ctx, err)
		}
	}
	if s.opened, err = origin.Normalize(page); err != nil {
		return "", "", err
	}
	found, err := f.awaitForm(ctx, s, account, targetID, opts)
	if err != nil {
		return targetID, "", err
	}
	if found {
		AtStage(ctx, StageFilling, hostOf(page))
		return targetID, "", nil
	}
	return targetID, hostOf(page), nil
}

// hostOf is the host and port of a page, as a person is told of it.
func hostOf(page string) string {
	u, err := url.Parse(page)
	if err != nil {
		return ""
	}
	return u.Host
}

// startedTab is the tab of a browser that was started on page. The tab is listed
// at that address only once the browser has it, and tabs that the browser
// restored may be listed before.
func (f *Filler) startedTab(
	ctx context.Context, s *session, account vault.AccountSummary, page string, opts Options,
) (string, error) {
	start := time.Now()
	for {
		pages, err := f.pages(ctx, s)
		if err != nil {
			return "", err
		}
		for _, p := range pages {
			if address, err := vault.PageURL(p.URL); err == nil && address == page {
				return p.ID, nil
			}
		}
		// The page may have led elsewhere.
		if time.Since(start) >= startedWait {
			targetID, err := f.selectTab(ctx, s, account, "", opts)
			if !acrederr.IsCode(err, acrederr.NoMatchingTab) || time.Since(start) >= loadWait {
				return targetID, err
			}
		}
		if err := pause(ctx); err != nil {
			return "", err
		}
	}
}

// unseen reports whether the page that was opened is one that the person never
// gave: the root of a site, where a form for an email address may be any form.
func (s *session) unseen(account vault.AccountSummary) bool {
	return s.opened != "" && account.SavedPage() == ""
}

// fitsOpened reports whether a page that was opened may be filled at site. The
// person has not seen it, so another host of the website gets no more than an
// agent would, as on a later page of a sign-in.
func (s *session) fitsOpened(account vault.AccountSummary, site string) bool {
	return account.Fit(site, true).Allowed() && (site == s.opened || account.Fit(site, false).Allowed())
}

// refuseOpened refuses a page that an opened one led to, and names it, since
// the person has not seen it.
func refuseOpened(account vault.AccountSummary, site string) error {
	host := strings.TrimPrefix(site, "https://")
	message := "the page led to " + host + ", which is not a site of the account, so nothing was filled"
	if account.Fit(site, true).Allowed() {
		message = "the page led to another host of the website, " + host +
			", so nothing was filled; sign in again to fill it there"
	}
	return &acrederr.Error{
		Code: acrederr.OriginNotAllowed, Message: message,
		Details: map[string]any{"alias": account.Alias, "origin": site},
	}
}

// awaitForm waits for the page in the tab to load, and then for it to show a
// sign-in form on a site of the account. It writes nothing, and reads no secret.
func (f *Filler) awaitForm(
	ctx context.Context, s *session, account vault.AccountSummary, targetID string, opts Options,
) (bool, error) {
	args := scriptArgs{Have: account.Fields, Named: scriptFields(account), Digits: account.TOTPDigits, Submit: true, Person: true}
	// For unseen, before the realms have a page.
	args.Unseen = s.unseen(account)
	start := time.Now()
	var until time.Time // set once the page has loaded
	var site string     // of the page that was looked at last
	defer func() {
		s.close()
		s.page = site
	}()
	for {
		var reply scriptReply
		var err error
		s.revoked = false
		if s.realm == nil {
			s.realm, err = f.open(ctx, s, targetID, opts)
		}
		if err == nil {
			reply, err = s.call(ctx, "ready", scriptArgs{})
		}
		if err == nil && !reply.Leaving && (!reply.Loading || time.Since(start) >= loadWait) {
			// A tab that has not loaded shows a blank page, with no site.
			if reply, err = s.call(ctx, "origin", scriptArgs{}); err == nil && strings.HasPrefix(reply.Origin, "http") {
				site = reply.Origin
				if until.IsZero() {
					until = time.Now().Add(formWait)
					AtStage(ctx, StageLooking, hostOf(site))
				}
				if s.fitsOpened(account, site) {
					reply, err = s.call(ctx, "detect", args)
					// A form may stand in a frame, found as the fill finds it.
					if err != nil && reply.Empty && account.Fit(site, false) == vault.FitExact {
						var held Realm
						reply, err = f.inFrames(ctx, s, targetID, account, nil, args, &held, reply, err)
					}
					// Anything but a page with no such field is for the fill to say.
					if err == nil || reply.Code != "" && reply.Code != acrederr.NoField && !reply.NewPassword {
						return true, nil
					}
					if reply.Code != "" {
						err = nil
					}
					// The next look starts at the page again.
					if s.top != nil {
						s.drop()
					}
				}
			}
		}
		switch {
		case ctx.Err() != nil:
			return false, ctx.Err()
		// It is there to stay.
		case errors.Is(err, errShowsError):
			return false, errNotLoaded()
		case errors.Is(err, ErrLost), acrederr.IsCode(err, acrederr.NoMatchingTab):
			return false, err
		case errors.Is(err, ErrGone):
			s.close()
		}
		if !until.IsZero() && time.Now().After(until) || until.IsZero() && time.Since(start) > loadWait {
			switch {
			// As after a redirect to a site that the extension may not enter.
			case err != nil && s.revoked:
				return false, err
			// ErrGone is all that is seen of a tab with no document yet.
			case site == "" && (err == nil || errors.Is(err, ErrGone)):
				return false, errNotLoaded()
			case site == "":
				return false, err
			case !s.fitsOpened(account, site):
				return false, refuseOpened(account, site)
			}
			return false, nil
		}
		if err := pause(ctx); err != nil {
			return false, err
		}
	}
}

// errNotLoaded is the refusal of an opened page that never was there to fill.
func errNotLoaded() error {
	return &acrederr.Error{Code: acrederr.PageUnresponsive, Message: "the page did not load"}
}

// pause waits between two looks at a page.
func pause(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(pollInterval):
		return nil
	}
}
