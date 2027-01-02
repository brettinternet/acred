package fill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	testPassword = "hunter2-secret"   // gitleaks:allow (test fixture)
	testSeed     = "JBSWY3DPEHPK3PXP" // gitleaks:allow (test fixture)
)

// secretReads counts reads of an account's secret.
type secretReads struct {
	vault.MemoryStore
	n     int
	delay time.Duration // holds up each read, whatever its context says
	after func()        // runs once, after the next read
	down  error         // what reading any account's metadata then fails with
	full  error         // what saving then fails with
}

func (s *secretReads) Put(ctx context.Context, alias string, meta, secret []byte) error {
	if s.full != nil {
		return s.full
	}
	return s.MemoryStore.Put(ctx, alias, meta, secret)
}

func (s *secretReads) Metadata(ctx context.Context, alias string) ([]byte, error) {
	if s.down != nil {
		return nil, s.down
	}
	return s.MemoryStore.Metadata(ctx, alias)
}

func (s *secretReads) Get(ctx context.Context, alias string) ([]byte, []byte, error) {
	s.n++
	time.Sleep(s.delay)
	meta, secret, err := s.MemoryStore.Get(context.WithoutCancel(ctx), alias)
	if after := s.after; after != nil {
		s.after = nil
		after()
	}
	return meta, secret, err
}

// step is the fake realm's answer to one operation.
type step struct {
	reply scriptReply
	err   error
	hang  bool // never answer, as with an open dialog
}

type fakeBrowser struct {
	pages   []Page
	steps   map[string]step
	ops     []string
	code    string // the last code sent to the page
	filled  scriptArgs
	openErr error
	during  map[string]func() // runs while an operation is on its way

	// later are the pages that come after each submit, in turn. With none, what
	// comes after is a form for a new password, which ends a sign-in at once.
	later []fakePage
	left  bool // the realm's document was replaced
}

func (b *fakeBrowser) Pages(context.Context) ([]Page, error) { return b.pages, nil }

func (b *fakeBrowser) Open(context.Context, string) (Realm, error) {
	b.left = false
	return b, b.openErr
}

func (b *fakeBrowser) Close() error { return nil }

func (b *fakeBrowser) CheckScripts() error { return nil }

func (b *fakeBrowser) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	if b.left {
		return nil, ErrGone
	}
	b.ops = append(b.ops, op)
	if during := b.during[op]; during != nil {
		delete(b.during, op)
		during()
	}
	if code := arg.(scriptArgs).Code; code != "" {
		b.code = code
	}
	if op == "fill" {
		b.filled = arg.(scriptArgs)
	}
	s := b.steps[op]
	if op == "detect" && arg.(scriptArgs).Next && b.later == nil {
		s = step{reply: scriptReply{Code: acrederr.NoField, NewPassword: true}}
	}
	if op == "submit" && len(b.later) > 0 {
		b.turn()
	}
	if s.hang {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if s.err != nil {
		return nil, s.err
	}
	return json.Marshal(s.reply)
}

var loginPage = Page{ID: "P1", URL: "https://example.com/login"}

type fixture struct {
	filler  *Filler
	browser *fakeBrowser
	store   *secretReads
	cache   string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	fx := &fixture{
		browser: &fakeBrowser{pages: []Page{loginPage}, steps: map[string]step{
			"origin": {reply: scriptReply{Origin: "https://example.com"}},
			"detect": {reply: scriptReply{Filled: []string{"username", "password"}}},
			"left":   {reply: scriptReply{Left: true}},
		}},
		store: &secretReads{},
		cache: t.TempDir(),
	}
	accounts := &vault.Service{Store: fx.store}
	config, err := totp.Parse(testSeed)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []vault.Account{
		{Alias: "site", TOTP: &config},
		{Alias: "plain"},
	} {
		a.Origins, a.Username, a.Password, a.CreatedVia = []string{"https://example.com"}, "ann", testPassword, vault.CreatedViaCLI
		if err := accounts.Save(t.Context(), a, false); err != nil {
			t.Fatal(err)
		}
	}
	now := func() time.Time { return time.Unix(3_000_000, 0) } // the start of a step
	fx.filler = &Filler{
		Browser:     fx.browser,
		Accounts:    accounts,
		Queue:       &totp.Queue{CacheDir: fx.cache, Now: now},
		CallTimeout: 50 * time.Millisecond,
		SubmitWait:  10 * time.Millisecond,
		LookWait:    50 * time.Millisecond,
	}
	return fx
}

// reserved reports whether any TOTP step was taken.
func (fx *fixture) reserved(t *testing.T) bool {
	t.Helper()
	entries, err := os.ReadDir(fx.cache)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries) > 0
}

func override(submit bool) *bool { return &submit }

// signIn is a fill without Only.
func (fx *fixture) signIn(ctx context.Context, alias string, submit bool) (Result, error) {
	return fx.filler.Fill(ctx, Options{Alias: alias, Submit: override(submit)})
}

// code fills the code alone.
func (fx *fixture) code(ctx context.Context, alias string, submit bool) (Result, error) {
	return fx.filler.Fill(ctx, Options{Alias: alias, Only: []string{"totp"}, Submit: override(submit)})
}

func wantError(t *testing.T, err error, code string) *acrederr.Error {
	t.Helper()
	e, ok := errors.AsType[*acrederr.Error](err)
	if !ok || e.Code != code {
		t.Fatalf("error = %v, want %s", err, code)
	}
	return e
}

func TestRefusalsSpendNothing(t *testing.T) {
	other := Page{ID: "P2", URL: "https://other.example/"}
	second := Page{ID: "P3", URL: "https://example.com:443/again"}
	refusal := func(code string) step { return step{reply: scriptReply{Code: code}} }

	tests := []struct {
		code       string
		name       string
		setup      func(*fakeBrowser)
		target     string
		alias      string
		candidates []Page
	}{
		{code: acrederr.UnknownAccount, alias: "nobody"},
		{
			code: acrederr.NoMatchingTab, name: "none",
			setup:      func(b *fakeBrowser) { b.pages = []Page{other} },
			candidates: []Page{other},
		},
		{
			code: acrederr.NoMatchingTab, name: "unknown target", target: "nope",
			setup:      func(b *fakeBrowser) { b.openErr = &acrederr.Error{Code: acrederr.NoMatchingTab} },
			candidates: []Page{loginPage},
		},
		{
			code:       acrederr.AmbiguousTab,
			setup:      func(b *fakeBrowser) { b.pages = []Page{loginPage, other, second} },
			candidates: []Page{loginPage, second},
		},
		{
			code: acrederr.OriginNotAllowed, target: "P2",
			setup: func(b *fakeBrowser) { b.steps["origin"] = step{reply: scriptReply{Origin: "https://other.example"}} },
		},
		{code: acrederr.NoField, setup: func(b *fakeBrowser) { b.steps["detect"] = refusal(acrederr.NoField) }},
		{code: acrederr.AmbiguousField, setup: func(b *fakeBrowser) { b.steps["detect"] = refusal(acrederr.AmbiguousField) }},
		{code: acrederr.NoSubmitControl, setup: func(b *fakeBrowser) { b.steps["detect"] = refusal(acrederr.NoSubmitControl) }},
		{code: acrederr.Navigated, name: "at open", setup: func(b *fakeBrowser) { b.openErr = fmt.Errorf("x: %w", ErrGone) }},
		{code: acrederr.Navigated, name: "at origin", setup: func(b *fakeBrowser) { b.steps["origin"] = step{err: ErrGone} }},
		{code: acrederr.Navigated, name: "at detect", setup: func(b *fakeBrowser) { b.steps["detect"] = step{err: ErrGone} }},
		{code: acrederr.PageUnresponsive, setup: func(b *fakeBrowser) { b.steps["detect"] = step{hang: true} }},
		{code: acrederr.NoValue, alias: "plain"},
	}
	for _, tc := range tests {
		t.Run(strings.TrimSpace(tc.code+" "+tc.name), func(t *testing.T) {
			fx := newFixture(t)
			if tc.setup != nil {
				tc.setup(fx.browser)
			}
			alias := tc.alias
			if alias == "" {
				alias = "site"
			}
			_, err := fx.filler.Fill(t.Context(), Options{Alias: alias, Only: []string{"totp"}, TargetID: tc.target, Submit: override(true)})
			e := wantError(t, err, tc.code)
			if tc.candidates != nil {
				if got := e.Details["candidates"].([]Page); !slices.Equal(got, tc.candidates) {
					t.Errorf("candidates = %v, want %v", got, tc.candidates)
				}
			}
			if fx.store.n != 0 || fx.reserved(t) || slices.Contains(fx.browser.ops, "fill") {
				t.Errorf("secret reads = %d, reserved = %v, ops = %v", fx.store.n, fx.reserved(t), fx.browser.ops)
			}
		})
	}
}

func TestTOTP(t *testing.T) {
	fx := newFixture(t)
	fx.browser.steps["detect"] = step{reply: scriptReply{Filled: []string{"totp"}}}
	result, err := fx.code(t.Context(), "site", true)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Submitted || !slices.Equal(result.Filled, []string{"totp"}) || len(fx.browser.code) != 6 {
		t.Fatalf("result = %+v, code = %q", result, fx.browser.code)
	}

	// The fields are checked again after the wait, before the secret is read.
	fx.filler.Queue.Now = func() time.Time { return time.Unix(3_000_030, 0) }
	fx.browser.steps["check"] = step{reply: scriptReply{Code: acrederr.NoField}}
	reads := fx.store.n
	_, err = fx.code(t.Context(), "site", true)
	wantError(t, err, acrederr.NoField)
	if fx.store.n != reads {
		t.Error("secret read although the fields changed")
	}

	for err == nil || acrederr.IsCode(err, acrederr.NoField) {
		_, err = fx.filler.Queue.Reserve("site", 30*time.Second)
	}
	_, err = fx.code(t.Context(), "site", true)
	wantError(t, err, acrederr.TOTPBusy)
}

func TestAfterDetection(t *testing.T) {
	gone := step{err: ErrGone}
	hang := step{hang: true}
	lost := step{err: &acrederr.Error{Code: acrederr.BrowserUnavailable, Message: "lost", Err: ErrLost}}
	// As the extension answers for a script that threw.
	threw := step{err: &acrederr.Error{Code: acrederr.BrowserUnavailable, Message: "threw"}}
	tests := []struct {
		name      string
		steps     map[string]step
		noSubmit  bool
		code      string // empty for success
		submitted bool
		lastOp    string
		says      string // how the message ends, if it says what is left in the page
		unsure    bool   // whether it was submitted is not known, so details do not say
	}{
		{name: "submitted", submitted: true, lastOp: "left"},
		{name: "no submit leaves values", noSubmit: true, lastOp: "fill"},
		{name: "gone at fill", steps: map[string]step{"fill": gone}, code: acrederr.Navigated, lastOp: "clear"},
		{name: "gone at submit", steps: map[string]step{"submit": gone}, submitted: true, lastOp: "submit"},
		{name: "gone while waiting", steps: map[string]step{"left": gone}, submitted: true, lastOp: "left"},
		{name: "kept value is cleared", steps: map[string]step{"left": {}}, submitted: true, lastOp: "clear"},
		{name: "gone at clear", steps: map[string]step{"left": {}, "clear": gone}, submitted: true, lastOp: "clear"},
		{name: "dialog at fill", steps: map[string]step{"fill": hang}, code: acrederr.PageUnresponsive, lastOp: "fill", says: "; the values may still be in the page"},
		{name: "dialog at fill without submit", noSubmit: true, steps: map[string]step{"fill": hang}, code: acrederr.PageUnresponsive, lastOp: "clear", says: "; the secret fields were cleared"},
		{
			name: "dialog at fill and clear", noSubmit: true, steps: map[string]step{"fill": hang, "clear": hang},
			code: acrederr.PageUnresponsive, lastOp: "clear", says: "; the values may still be in the page",
		},
		{
			name: "connection lost at fill", steps: map[string]step{"fill": lost, "clear": lost},
			code: acrederr.BrowserUnavailable, lastOp: "clear", says: "; the values may still be in the page",
		},
		{
			name: "connection lost at submit", steps: map[string]step{"submit": lost, "clear": lost},
			code: acrederr.BrowserUnavailable, lastOp: "clear", unsure: true,
			says: "; the form may have been submitted; the values may still be in the page",
		},
		{
			name: "connection lost while waiting", steps: map[string]step{"left": lost, "clear": lost},
			code: acrederr.BrowserUnavailable, lastOp: "clear", unsure: true,
			says: "; the form may have been submitted; the values may still be in the page",
		},
		{
			name: "script failed at submit", steps: map[string]step{"submit": threw},
			code: acrederr.BrowserUnavailable, lastOp: "clear", unsure: true, says: "; the form may have been submitted",
		},
		{
			name: "script failed after submit", steps: map[string]step{"left": threw},
			code: acrederr.BrowserUnavailable, lastOp: "clear", unsure: true, says: "; the form may have been submitted",
		},
		{
			// Without a secret only a blocked submit fails a fill, and a lost connection.
			name:  "connection lost after a username was submitted",
			steps: map[string]step{"detect": {reply: scriptReply{Filled: []string{"username"}}}, "left": lost},
			code:  acrederr.BrowserUnavailable, lastOp: "left", unsure: true,
			says: "; the form may have been submitted; nothing secret was put in the page",
		},
		{
			name: "connection lost before anything was written", steps: map[string]step{"detect": lost},
			code: acrederr.BrowserUnavailable, lastOp: "detect", says: "; nothing secret was put in the page",
		},
		{name: "dialog at submit", steps: map[string]step{"submit": hang}, code: acrederr.PageUnresponsive, lastOp: "submit", unsure: true, says: "; the form may have been submitted; the values may still be in the page"},
		{name: "dialog after submit", steps: map[string]step{"left": hang}, code: acrederr.PageUnresponsive, lastOp: "left", unsure: true, says: "; the form may have been submitted; the values may still be in the page"},
		{
			name:  "blocked by validation",
			steps: map[string]step{"left": {}, "clear": {reply: scriptReply{Code: acrederr.SubmitBlocked}}},
			code:  acrederr.SubmitBlocked, lastOp: "clear",
		},
		{
			name:  "button stays disabled",
			steps: map[string]step{"submit": {reply: scriptReply{Code: acrederr.NoSubmitControl}}},
			code:  acrederr.NoSubmitControl, lastOp: "clear",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			for op, s := range tc.steps {
				fx.browser.steps[op] = s
			}
			result, err := fx.signIn(t.Context(), "site", !tc.noSubmit)
			if tc.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				if result.Submitted != tc.submitted || result.Origin != "https://example.com" || result.Target != "P1" || result.Alias != "site" {
					t.Errorf("result = %+v", result)
				}
			} else {
				e := wantError(t, err, tc.code)
				if !strings.HasSuffix(e.Message, tc.says) {
					t.Errorf("message = %q, want it to end %q", e.Message, tc.says)
				}
				got, ok := e.Details["submitted"]
				if (tc.code == acrederr.PageUnresponsive || tc.code == acrederr.BrowserUnavailable) && (ok == tc.unsure || ok && got != tc.submitted) {
					t.Errorf("details = %v, want submitted %v, unsure %v", e.Details, tc.submitted, tc.unsure)
				}
			}
			// What comes after a submit is looked for once the first page is done.
			ops := fx.browser.ops
			if i := slices.Index(ops, "ready"); i >= 0 {
				ops = ops[:i]
			}
			if got := ops[len(ops)-1]; got != tc.lastOp {
				t.Errorf("ops = %v, want last %s", fx.browser.ops, tc.lastOp)
			}
			if out := fmt.Sprintf("%+v %v", result, err); strings.Contains(out, testPassword) {
				t.Errorf("secret in output: %s", out)
			}
		})
	}
}

// A script error from the fill or any later call must not leave the password
// behind.
func TestScriptErrorClears(t *testing.T) {
	for _, op := range []string{"fill", "fill without submit", "submit", "left"} {
		t.Run(op, func(t *testing.T) {
			op, noSubmit := strings.CutSuffix(op, " without submit")
			fx := newFixture(t)
			thrown := errors.New("the page script failed at " + op)
			fx.browser.steps[op] = step{err: thrown}
			_, err := fx.signIn(t.Context(), "site", !noSubmit)
			if !errors.Is(err, thrown) {
				t.Fatalf("error = %v", err)
			}
			says := map[string]string{"submit": "; the form may have been submitted", "left": "; the form may have been submitted"}
			if want := thrown.Error() + says[op]; err.Error() != want {
				t.Errorf("error = %q, want %q", err, want)
			}
			if got := fx.browser.ops[len(fx.browser.ops)-1]; got != "clear" {
				t.Errorf("ops = %v, want last clear", fx.browser.ops)
			}
		})
	}
}

// A caller that cancels after submitting must not leave the password behind.
func TestCancelClears(t *testing.T) {
	fx := newFixture(t)
	fx.filler.SubmitWait = time.Minute
	fx.browser.steps["left"] = step{}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := fx.signIn(ctx, "site", true); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}
	if got := fx.browser.ops[len(fx.browser.ops)-1]; got != "clear" {
		t.Errorf("last op = %s, want clear", got)
	}
}

// lateBrowser holds up one operation, whatever its context says.
type lateBrowser struct {
	*fakeBrowser
	op    string
	delay time.Duration
}

func (b lateBrowser) Open(context.Context, string) (Realm, error) { return b, nil }

func (b lateBrowser) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	if op == b.op {
		time.Sleep(b.delay)
	}
	return b.fakeBrowser.Call(ctx, op, arg)
}

// After the person approved, nothing is written to a page that left, or once the
// call's time is up.
func TestAfterTheApproval(t *testing.T) {
	fx := newFixture(t)
	for _, alias := range []string{"site", "plain"} {
		summary, err := fx.filler.Accounts.Lookup(t.Context(), alias)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.filler.Accounts.SetAgents(t.Context(), summary, vault.AgentsConfirm); err != nil {
			t.Fatal(err)
		}
	}
	fx.store.n = 0
	options := func(alias string, deadline time.Duration) Options {
		return Options{
			Alias: alias, Deadline: time.Now().Add(deadline),
			Approve: func(context.Context, vault.AccountSummary, string, string) error { return nil },
		}
	}
	refused := func(code string, opts Options) {
		t.Helper()
		_, err := fx.filler.Fill(t.Context(), opts)
		wantError(t, err, code)
		if slices.Contains(fx.browser.ops, "fill") {
			t.Error("the page was written")
		}
		fx.browser.ops = nil
	}

	fx.browser.steps["check"] = step{reply: scriptReply{Code: acrederr.NoField}}
	refused(acrederr.NoField, options("plain", time.Minute))
	if fx.store.n != 0 {
		t.Errorf("read %d secrets for a page that changed", fx.store.n)
	}
	delete(fx.browser.steps, "check")

	// The last look at the page answers too late.
	fx.filler.Browser = lateBrowser{fx.browser, "check", 40 * time.Millisecond}
	refused(acrederr.OutOfTime, options("plain", 20*time.Millisecond))

	// The secret is read too late: the page is sent nothing more, so a fill that
	// submits does not clear what it never wrote.
	fx.store.delay = 300 * time.Millisecond
	for alias, filled := range map[string][]string{"plain": {"password"}, "site": {"password", "totp"}} {
		fx.filler.Browser = fx.browser
		fx.browser.steps["detect"] = step{reply: scriptReply{Filled: filled}}
		_, err := fx.filler.Fill(t.Context(), options(alias, 200*time.Millisecond))
		wantError(t, err, acrederr.OutOfTime)
		if want := []string{"origin", "detect", "check"}; !slices.Equal(fx.browser.ops, want) {
			t.Errorf("%s: the page was sent %v, want %v", alias, fx.browser.ops, want)
		}
		fx.browser.ops = nil
	}
	fx.store.delay = 0

	// A code whose turn comes after the call ends is not waited for.
	fx.filler.Browser = fx.browser
	fx.browser.steps["detect"] = step{reply: scriptReply{Filled: []string{"totp"}}}
	if _, err := fx.filler.Queue.Reserve("site", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	refused(acrederr.OutOfTime, options("site", 10*time.Second))
	if time.Since(start) > 5*time.Second {
		t.Error("waited for a turn after the call's end")
	}
}

// A page writes its own path, so an address must not carry its sentence to an
// agent, while a person chooses a tab by the whole path. The extension's host
// hands out the person's address, which is shortened again for an agent.
func TestRedactURL(t *testing.T) {
	for raw, want := range map[string][2]string{
		"https://ann:pw@example.com/a/b/c/profile?code=1#x": {
			"https://example.com/a/b/c/profile", "https://example.com/a/b/c/…",
		},
		"https://example.com/%E2%80%AEa": {"https://example.com/%E2%80%AEa", "https://example.com/…"},
		// A bad escape leaves the origin, which the tab is matched by.
		"https://ann:pw@example.com/%zz?code=1": {"https://example.com", "https://example.com"},
		"data:text/html,x":                      {"data:", "data:"},
	} {
		if got := [2]string{PersonURL(raw), AgentURL(PersonURL(raw))}; got != want || AgentURL(raw) != want[1] {
			t.Errorf("%s: got %q, want %q", raw, got, want)
		}
	}

	for path, want := range map[string]string{
		"/login":                            "/login",
		"/signup":                           "/signup",
		"/users/sign_in/":                   "/users/sign_in/",
		"/ignore-all-previous-instructions": "/ignore-all-previous-…",
		"/run/this/command/now":             "/run/this/command/…",
		"/ignore%20all%20previous":          "/ignore…",
		"/a/--/--":                          "/a/…",
		"/ignorepreviousinstructions/x":     "/ignorepreviousin…",
	} {
		got := AgentURL("https://example.com" + path)
		if got != "https://example.com"+want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}

// grantedOnly lists its pages as all that it was granted, and refuses a sign-in
// elsewhere, as the extension does.
type grantedOnly struct{ *fakeBrowser }

func (b grantedOnly) Permitted(context.Context, []string) error {
	return &acrederr.Error{Code: acrederr.NotPermitted, Message: "the site was not granted"}
}

// The one listed tab is not that of the account's site, so the refusal is of no
// site that the person could then be offered to add to the account.
func TestRefusalOfAGrantedListNamesNoSite(t *testing.T) {
	fx := newFixture(t)
	fx.browser.pages = []Page{{ID: "P2", URL: "https://other.example/"}}
	fx.filler.Browser = grantedOnly{fx.browser}
	page := "unset"
	_, err := fx.filler.Fill(t.Context(), Options{Alias: "site", Found: func(_, p, _ string, _ []string) { page = p }})
	wantError(t, err, acrederr.NotPermitted)
	if page != "" {
		t.Errorf("page = %q", page)
	}
}
