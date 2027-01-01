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

// frameWait bounds the look into one frame, so that a frame that hangs, as an
// advertisement may, costs the others little.
const frameWait = time.Second

// What is said where no frame was filled.
const (
	adviceOtherFrame = "a frame is filled only when the account has both its origin and the page's"
	adviceUnreached  = "acred cannot look into a frame of the page; with the extension, allow the frame's site too"
)

// errLoading is a frame of the account that has not loaded, on a later step.
var errLoading = &noStep{ended: EndedDone, wait: true, loading: true}

// candidate is a frame with something to fill, and what detection said of it.
type candidate struct {
	realm  Realm
	origin string
	reply  scriptReply
	err    error
}

// inFrames looks for the fields of a page in its frames, once its main frame has
// none, which answered reply and refused. A frame counts only if it is directly
// in the main frame, is shown, and its origin is one of the account's. With one
// such frame the session goes on in it, and this returns what detection said
// there. *held is the frame of the page before, which is looked at first and set
// to nil once it is no longer one to fill.
func (f *Filler) inFrames(
	ctx context.Context, s *session, targetID string, account vault.AccountSummary, next *follow,
	args scriptArgs, held *Realm, reply scriptReply, refused error,
) (scriptReply, error) {
	main := s.realm
	if *held != nil {
		s.realm, s.top = *held, main
		origin, err := s.call(ctx, "origin", scriptArgs{})
		var got scriptReply
		if err == nil && account.Fit(origin.Origin, false) == vault.FitExact {
			if err = s.stillShown(ctx); err == nil {
				got, err = s.call(ctx, "detect", args)
				if !got.Empty && (err == nil || got.Code != "" && !got.NewPassword) {
					s.frame = origin.Origin
					return got, err
				}
			}
		}
		_ = (*held).Close()
		*held, s.realm, s.top = nil, main, nil
		// What is no longer there, or no longer shown, is looked for anew.
		if err != nil && got.Code == "" && !errors.Is(err, ErrGone) && !acrederr.IsCode(err, acrederr.NoField) {
			return scriptReply{}, err
		}
	}

	if _, ok := f.Browser.(Framed); !ok {
		return reply, refused
	}
	shown, err := s.call(ctx, "frames", scriptArgs{})
	if err != nil {
		return scriptReply{}, err
	}
	if len(shown.Shown) == 0 {
		return reply, refused
	}
	// Only the first frame to fill is held open: a second is ambiguous.
	var found []candidate
	var others []string
	reached, loading := map[int]bool{}, false
	defer func() {
		if len(found) > 0 && found[0].realm != s.realm {
			_ = found[0].realm.Close()
		}
	}()
	// look adds the frame to found, if it is one to fill, and reports whether to
	// hold its realm.
	look := func(ctx context.Context, probe *session) (bool, error) {
		place, err := probe.call(ctx, "place", scriptArgs{})
		if err != nil || !slices.Contains(shown.Shown, place.Index) {
			return false, err
		}
		origin, err := probe.call(ctx, "origin", scriptArgs{})
		if err != nil {
			return false, err
		}
		reached[place.Index] = true
		// A frame without an address of its own, such as about:srcdoc or a
		// blob, is not filled, whatever origin it took from who made it. Nor is
		// one with no origin, as a sandboxed one.
		if !place.Web || !strings.HasPrefix(origin.Origin, "http") {
			return false, nil
		}
		if account.Fit(origin.Origin, false) != vault.FitExact {
			others = append(others, origin.Origin)
			return false, nil
		}
		// A form is not filled before what submits it is there.
		if next != nil {
			ready, err := probe.call(ctx, "ready", scriptArgs{})
			if err != nil {
				return false, err
			}
			if ready.Leaving || ready.Loading && next.waitLoad {
				loading = true
				return false, nil
			}
		}
		got, err := probe.call(ctx, "detect", args)
		switch {
		case got.Empty || got.NewPassword:
			return false, nil
		case err != nil && got.Code == "":
			return false, err
		}
		found = append(found, candidate{realm: probe.realm, origin: origin.Origin, reply: got, err: err})
		return len(found) == 1, nil
	}
	if _, err := f.eachFrame(ctx, s, targetID, look); err != nil {
		return scriptReply{}, err
	}

	switch {
	case loading:
		return scriptReply{}, errLoading
	case len(found) == 1:
		s.realm, s.top, s.frame = found[0].realm, main, found[0].origin
		if err := s.stillShown(ctx); err != nil {
			return scriptReply{}, err
		}
		return found[0].reply, found[0].err
	case len(found) == 0:
		if next != nil {
			if err := f.frameFilled(ctx, s, targetID, account, next); err != nil {
				return scriptReply{}, err
			}
		}
		if e, ok := errors.AsType[*acrederr.Error](refused); ok {
			switch {
			case len(others) > 0:
				e.Details["frames"], e.Details["advice"] = others, adviceOtherFrame
			case f.ungranted(ctx, s.timeout, shown, reached):
				e.Details["advice"] = adviceUnreached
			}
		}
		return reply, refused
	}
	origins := make([]string, len(found))
	for i, frame := range found {
		origins[i] = frame.origin
	}
	slices.Sort(origins)
	return scriptReply{Code: acrederr.AmbiguousField}, &acrederr.Error{
		Code:    acrederr.AmbiguousField,
		Message: "acred cannot tell which frame of the page to fill",
		Details: map[string]any{"frames": origins},
	}
}

// eachFrame opens a realm in each frame below the main frame that the browser
// reaches, one at a time, and closes it unless look keeps it. A frame that has
// gone, that the browser gives no access to, or that does not answer in time is
// passed over, and so is one that shows an error page. listed is false where a
// frame that hangs kept the browser from listing any, as it can the extension.
func (f *Filler) eachFrame(
	ctx context.Context, s *session, targetID string, look func(context.Context, *session) (bool, error),
) (listed bool, err error) {
	framed := f.Browser.(Framed)
	listCtx, cancel := context.WithTimeout(ctx, min(2*frameWait, s.timeout))
	defer cancel()
	frames, err := framed.Frames(listCtx, targetID)
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case errors.Is(err, context.DeadlineExceeded):
		return false, nil
	case err != nil:
		return false, s.fail(ctx, err)
	}
	for _, id := range frames {
		err := func() error {
			frameCtx, cancel := context.WithTimeout(ctx, min(frameWait, s.timeout))
			defer cancel()
			realm, err := framed.OpenFrame(frameCtx, targetID, id)
			if err != nil {
				return err
			}
			keep, err := look(frameCtx, &session{realm: realm, timeout: s.timeout})
			if !keep {
				_ = realm.Close()
			}
			return err
		}()
		switch {
		case ctx.Err() != nil:
			return true, ctx.Err()
		case err == nil, errors.Is(err, ErrGone), errors.Is(err, context.DeadlineExceeded),
			acrederr.IsCode(err, acrederr.Navigated), acrederr.IsCode(err, acrederr.NotPermitted),
			acrederr.IsCode(err, acrederr.PageUnresponsive):
		default:
			return true, s.fail(ctx, err)
		}
	}
	return true, nil
}

// frameFilled judges what a frame that was filled shows now, where the page
// around it is still the same and shows it: an error page, a site that is not
// the account's, or one that the browser gives no access to, each ends the
// sign-in as it would in the main frame. s is on the main frame.
func (f *Filler) frameFilled(
	ctx context.Context, s *session, targetID string, account vault.AccountSummary, next *follow,
) error {
	if _, ok := f.Browser.(Framed); !ok {
		return nil
	}
	page, err := s.call(ctx, "frames", scriptArgs{})
	if err != nil || page.At == nil || *page.At < 0 {
		return err
	}
	reached := false
	var shows error
	listed, err := f.eachFrame(ctx, s, targetID, func(ctx context.Context, probe *session) (bool, error) {
		place, err := probe.call(ctx, "place", scriptArgs{})
		if err != nil || place.Index != *page.At {
			return false, err
		}
		reached = true
		ready, err := probe.call(ctx, "ready", scriptArgs{})
		if err != nil {
			return false, err
		}
		if ready.Leaving || ready.Loading && next.waitLoad {
			shows = errLoading
			return false, nil
		}
		origin, err := probe.call(ctx, "origin", scriptArgs{})
		switch {
		case err != nil:
			return false, err
		case !strings.HasPrefix(origin.Origin, "http"):
			shows = ErrorPage()
		case account.Fit(origin.Origin, false) != vault.FitExact:
			shows = notOnSite(account, origin.Origin, vault.FitNone, "")
		}
		return false, nil
	})
	switch {
	case err != nil || !listed:
		return err
	case reached:
		return shows
	// It may be on its way from one document to the next.
	case next.waitLoad:
		return errLoading
	}
	s.revoked = true
	return &acrederr.Error{Code: acrederr.NotPermitted, Message: "acred has no access to what the frame shows now"}
}

// gave records that the document being filled was sent the values of a step,
// and whether the password was one.
func (s *session) gave(password bool) {
	if s.gotPassword && !password {
		return
	}
	s.got, s.gotPassword = "", password
	if s.frame != s.page {
		s.got = s.frame
	}
}

// ungranted reports whether a shown frame that was not reached has an address of
// a site that the browser has no access to, which a person can allow.
func (f *Filler) ungranted(ctx context.Context, timeout time.Duration, shown scriptReply, reached map[int]bool) bool {
	access, ok := f.Browser.(Access)
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for i, site := range shown.Sites {
		if site != "" && i < len(shown.Shown) && !reached[shown.Shown[i]] &&
			acrederr.IsCode(access.Permitted(ctx, []string{site}), acrederr.NotPermitted) {
			return true
		}
	}
	return false
}

// stillShown refuses a frame that the page has hidden, moved, or taken out, and
// has the page remember which of its frames is being filled.
func (s *session) stillShown(ctx context.Context) error {
	place, err := s.call(ctx, "place", scriptArgs{})
	if err != nil {
		return err
	}
	frame := s.realm
	s.realm = s.top
	page, err := s.call(ctx, "frames", scriptArgs{Keep: &place.Index})
	s.realm = frame
	if err == nil && !slices.Contains(page.Shown, place.Index) {
		err = &acrederr.Error{Code: acrederr.NoField, Message: "the frame is no longer shown; retry"}
	}
	return err
}

// drop closes the realm of a document that has gone: of a frame alone, where the
// page around it may still be there.
func (s *session) drop() {
	if s.top == nil {
		s.close()
		return
	}
	_ = s.realm.Close()
	s.realm, s.top, s.frame = s.top, nil, ""
}
