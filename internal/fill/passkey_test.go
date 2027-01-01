package fill

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/vault"
)

// pageWorld is a page that asks for a passkey, and records all it is sent.
type pageWorld struct {
	*fakeBrowser
	rp     string
	gone   bool // it stops waiting before it is answered
	odd    bool // its reply to the answer says nothing
	sent   []string
	during func() // runs while the answer is on its way

	ops      []string
	allowed  []string // of a sign-in
	replaced bool     // another document took the place of the one acred is in
	busy     bool     // it does not reply to the answer in time, and may still take it
	lost     bool     // the connection is lost as the answer is sent
	twice    bool     // it asks twice at once
}

func (p *pageWorld) Open(context.Context, string) (Realm, error) { return p, nil }

func (p *pageWorld) Main(context.Context) (Realm, error) { return mainPage{p}, nil }

type mainPage struct{ p *pageWorld }

func (m mainPage) Close() error { return nil }

func (m mainPage) Call(_ context.Context, op string, arg any) (json.RawMessage, error) {
	data, err := json.Marshal(arg)
	if err != nil {
		return nil, err
	}
	m.p.sent = append(m.p.sent, string(data))
	m.p.ops = append(m.p.ops, op)
	if m.p.replaced && op != "wait" {
		return nil, ErrGone
	}
	if op == "answer" && m.p.during != nil {
		m.p.during()
	}
	if op == "answer" && m.p.lost {
		return nil, &acrederr.Error{Code: acrederr.BrowserUnavailable, Message: "lost", Err: ErrLost}
	}
	if op == "answer" && m.p.busy {
		return nil, context.DeadlineExceeded
	}
	gone := op == "answer" && m.p.gone
	reply := passkeyReply{Gone: &gone}
	if op == "answer" && m.p.odd {
		reply.Gone = nil
	}
	if op == "wait" {
		reply.Request = &passkeyRequest{ID: 1, Challenge: "Y2hhbGxlbmdl", User: "dXNlcg", Allowed: m.p.allowed}
		if m.p.rp != "" {
			reply.Request.RP = &m.p.rp
		}
		if m.p.twice {
			reply.Request, reply.Several = nil, true
		}
	}
	return json.Marshal(reply)
}

func TestRegisterPasskey(t *testing.T) {
	fx := newFixture(t)
	page := &pageWorld{fakeBrowser: fx.browser}
	fx.filler.Browser = page
	register := func() (Result, error) {
		return fx.filler.Fill(t.Context(), Options{
			Alias: "site", Only: []string{FieldNewPasskey},
			Authorize: func(vault.AccountSummary) error { return nil },
		})
	}
	account := func() vault.Account {
		t.Helper()
		summary, err := fx.filler.Accounts.Lookup(t.Context(), "site")
		if err != nil {
			t.Fatal(err)
		}
		a, err := fx.filler.Accounts.Reveal(t.Context(), summary)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}

	page.rp = "other.com"
	_, err := register()
	wantError(t, err, acrederr.PasskeyRefused)
	if account().Passkey != nil {
		t.Fatal("saved a passkey for another relying party")
	}

	// A key the site never received must not stay, or take the place of one.
	page.rp, page.gone = "", true
	_, err = register()
	wantError(t, err, acrederr.PasskeyRefused)
	if account().Passkey != nil {
		t.Fatal("kept a passkey the page did not take")
	}

	page.gone = false
	result, err := register()
	if err != nil {
		t.Fatal(err)
	}
	a := account()
	if a.Passkey == nil || a.Password != testPassword || a.TOTP == nil || a.Username != "ann" {
		t.Fatalf("account = %v", a)
	}
	output, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	key := base64.RawURLEncoding.EncodeToString(a.Passkey.PrivateKey)
	for _, text := range append(page.sent, string(output)) {
		if strings.Contains(text, key[:40]) || strings.Contains(text, testPassword) || strings.Contains(text, testSeed) {
			t.Fatalf("a secret left acred: %s", text)
		}
	}

	// A reply that confirms nothing is not a yes.
	page.odd = true
	_, err = fx.filler.Fill(t.Context(), Options{
		Alias: "site", Only: []string{FieldNewPasskey},
		Authorize: func(vault.AccountSummary) error { return nil },
		Replace:   func(context.Context, vault.AccountSummary) error { return nil },
	})
	wantError(t, err, acrederr.PasskeyRefused)
	if string(account().Passkey.CredentialID) != string(a.Passkey.CredentialID) {
		t.Fatal("dropped the old passkey for one the page did not confirm")
	}

	// An agent adds no passkey to an account set to confirm without the
	// person, and the setting outlasts one that they approve.
	page.odd = false
	summary, err := fx.filler.Accounts.Lookup(t.Context(), "site")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.filler.Accounts.SetAgents(t.Context(), summary, vault.AgentsConfirm); err != nil {
		t.Fatal(err)
	}
	replace := func(approve error) error {
		_, err := fx.filler.Fill(t.Context(), Options{
			Alias: "site", Only: []string{FieldNewPasskey},
			Authorize: func(vault.AccountSummary) error { return nil },
			Replace:   func(context.Context, vault.AccountSummary) error { return nil },
			Approve:   func(context.Context, vault.AccountSummary, string, string) error { return approve },
		})
		return err
	}
	declined := errors.New("declined")
	reads := fx.store.n
	if err := replace(declined); !errors.Is(err, declined) || fx.store.n != reads {
		t.Fatalf("declined: %v, %d secret reads", err, fx.store.n-reads)
	}
	if err := replace(nil); err != nil {
		t.Fatal(err)
	}
	if got := account(); got.Agents != vault.AgentsConfirm || string(got.Passkey.CredentialID) == string(a.Passkey.CredentialID) {
		t.Fatalf("agents = %q, or the passkey was not replaced", got.Agents)
	}

	// Once the time is up, the page is sent nothing and its request waits.
	page.sent = nil
	_, err = fx.filler.Fill(t.Context(), Options{
		Alias: "site", Only: []string{FieldNewPasskey}, Deadline: time.Now().Add(100 * time.Millisecond),
		Authorize: func(vault.AccountSummary) error { return nil },
		Approve:   func(context.Context, vault.AccountSummary, string, string) error { return nil },
		Replace: func(ctx context.Context, _ vault.AccountSummary) error {
			<-ctx.Done()
			return ctx.Err()
		},
	})
	wantError(t, err, acrederr.OutOfTime)
	if len(page.sent) != 1 {
		t.Errorf("the page was sent %v, want only the wait", page.sent)
	}

	// The old passkey comes back even if the setting was changed while the page
	// was answered.
	kept := account().Passkey.CredentialID
	page.gone, page.during = true, func() {
		summary, err := fx.filler.Accounts.Lookup(t.Context(), "site")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.filler.Accounts.SetAgents(t.Context(), summary, vault.AgentsDeny); err != nil {
			t.Fatal(err)
		}
	}
	wantError(t, replace(nil), acrederr.PasskeyRefused)
	if got := account(); string(got.Passkey.CredentialID) != string(kept) || got.Agents != vault.AgentsDeny {
		t.Fatalf("agents = %q, or the old passkey was lost", got.Agents)
	}
}

// Nothing is signed for a request, a document, or a question that did not pass,
// and the private key is read only for one that did.
func TestSignInWithPasskey(t *testing.T) {
	fx := newFixture(t)
	page := &pageWorld{fakeBrowser: fx.browser}
	fx.filler.Browser = page
	_, err := fx.filler.Fill(t.Context(), Options{
		Alias: "site", Only: []string{FieldNewPasskey},
		Authorize: func(vault.AccountSummary) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	summary, err := fx.filler.Accounts.Lookup(t.Context(), "site")
	if err != nil {
		t.Fatal(err)
	}
	if summary, err = fx.filler.Accounts.SetAgents(t.Context(), summary, vault.AgentsConfirm); err != nil {
		t.Fatal(err)
	}
	account, err := fx.filler.Accounts.Reveal(t.Context(), summary)
	if err != nil {
		t.Fatal(err)
	}

	yes := func(context.Context, vault.AccountSummary, string, string) error { return nil }
	declined := errors.New("declined")
	// register gives the account its passkey, as one for rpID.
	register := func(t *testing.T, rpID string) {
		t.Helper()
		now, err := fx.filler.Accounts.Lookup(t.Context(), "site")
		if err != nil {
			t.Fatal(err)
		}
		own := *account.Passkey
		own.RPID = rpID
		if _, _, err := fx.filler.Accounts.SetPasskey(t.Context(), now, &own); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		rp       string
		own      string // the relying party of the passkey, if not the page's
		twice    bool
		allowed  []string
		approve  func(context.Context, vault.AccountSummary, string, string) error
		deadline time.Duration
		signs    bool
	}{
		"another relying party": {rp: "other.com", approve: yes},
		"a public suffix":       {rp: "com", approve: yes},
		// The page may ask for its own host, and the passkey is still not for it.
		"a passkey of another relying party": {own: "other.com", approve: yes},
		"two requests at once":               {twice: true, approve: yes},
		"a list without its key":             {allowed: []string{"b3RoZXI"}, approve: yes},
		"declined": {approve: func(context.Context, vault.AccountSummary, string, string) error {
			return declined
		}},
		"no way to ask": {},
		"a replaced document": {approve: func(context.Context, vault.AccountSummary, string, string) error {
			page.replaced = true
			return nil
		}},
		"no time left": {deadline: 50 * time.Millisecond, approve: func(ctx context.Context, _ vault.AccountSummary, _, _ string) error {
			<-ctx.Done()
			return nil
		}},
		"approved": {approve: yes, signs: true},
	} {
		t.Run(name, func(t *testing.T) {
			page.rp, page.allowed, page.replaced, page.sent, page.ops = c.rp, c.allowed, false, nil, nil
			page.twice = c.twice
			if c.own != "" {
				register(t, c.own)
				defer register(t, account.Passkey.RPID)
			}
			asked := 0
			opts := Options{Alias: "site", Only: []string{vault.FieldPasskey}}
			if c.approve != nil {
				opts.Approve = func(ctx context.Context, a vault.AccountSummary, origin, _ string) error {
					asked++
					if reads := fx.store.n; reads != 0 {
						t.Errorf("%d secret reads before the question", reads)
					}
					return c.approve(ctx, a, origin, "")
				}
			}
			if c.deadline != 0 {
				opts.Deadline = time.Now().Add(c.deadline)
			}
			fx.store.n = 0
			result, err := fx.filler.Fill(t.Context(), opts)
			answers := 0
			for _, op := range page.ops {
				if op == "answer" {
					answers++
				}
			}
			if !c.signs {
				if err == nil || answers != 0 || fx.store.n != 0 {
					t.Fatalf("err = %v, %d answers, %d secret reads", err, answers, fx.store.n)
				}
				return
			}
			if err != nil || answers != 1 || asked != 1 || result.Passkey.Status != PasskeySigned {
				t.Fatalf("result = %+v, err = %v, %d answers, asked %d times", result, err, answers, asked)
			}
			key := base64.RawURLEncoding.EncodeToString(account.Passkey.PrivateKey)
			output, _ := json.Marshal(result)
			for _, text := range append(page.sent, string(output)) {
				// The end of the key, since its start names only the algorithm.
				if strings.Contains(text, key[len(key)/2:][:30]) || strings.Contains(text, testPassword) {
					t.Fatalf("a secret left acred: %s", text)
				}
			}
		})
	}

	// An answer that is not confirmed says nothing else of the page, also where
	// the connection is lost.
	page.rp, page.allowed, page.replaced, page.twice, page.lost = "", nil, false, false, true
	_, err = fx.filler.Fill(t.Context(), Options{Alias: "site", Only: []string{vault.FieldPasskey}, Approve: yes})
	page.lost = false
	unconfirmed := wantError(t, err, acrederr.BrowserUnavailable)
	const want = "acred signed the request and could not confirm that the page took the answer; " +
		"check whether it signed in before trying again"
	if _, says := unconfirmed.Details["submitted"]; unconfirmed.Message != want || says {
		t.Errorf("message = %q, details = %v", unconfirmed.Message, unconfirmed.Details)
	}

	// A sign-in says what was stored of backup (BE): a passkey that does not say
	// was registered as not eligible, and a site compares the two.
	for _, eligible := range []bool{false, true} {
		now, err := fx.filler.Accounts.Lookup(t.Context(), "site")
		if err != nil {
			t.Fatal(err)
		}
		own := *account.Passkey
		own.BackupEligible = eligible
		if _, _, err := fx.filler.Accounts.SetPasskey(t.Context(), now, &own); err != nil {
			t.Fatal(err)
		}
		page.rp, page.allowed, page.replaced, page.twice, page.sent = "", nil, false, false, nil
		if _, err := fx.filler.Fill(t.Context(), Options{Alias: "site", Only: []string{vault.FieldPasskey}, Approve: yes}); err != nil {
			t.Fatal(err)
		}
		var answer passkeyArgs
		if err := json.Unmarshal([]byte(page.sent[len(page.sent)-1]), &answer); err != nil {
			t.Fatal(err)
		}
		data, err := base64.RawURLEncoding.DecodeString(answer.AuthenticatorData)
		if err != nil || len(data) != 37 || data[32]&0x08 != 0 != eligible || data[32]&0x10 != 0 {
			t.Fatalf("eligible %v: authenticator data %x, %v", eligible, data, err)
		}
	}

	// On another host of the website an agent asks before it signs, and the
	// relying party still decides once the person has said yes.
	const gist = "https://gist.example.com"
	fx.browser.steps["origin"] = step{reply: scriptReply{Origin: gist}}
	for _, c := range []struct {
		name, rp     string
		yes          bool
		asked, signs int
	}{
		{"no", "example.com", false, 1, 0},
		{"a relying party of the host alone", "", true, 0, 0},
		{"yes", "example.com", true, 1, 1},
		// The host is a site of the account by now.
		{"a relying party of the added host", "", true, 0, 0},
	} {
		page.rp, page.allowed, page.replaced, page.twice, page.sent, page.ops = c.rp, nil, false, false, nil, nil
		asked := 0
		fx.store.n = 0
		_, err := fx.filler.Fill(t.Context(), Options{
			Alias: "site", Only: []string{vault.FieldPasskey}, Approve: yes,
			Widen: func(ctx context.Context, a vault.AccountSummary, origin string) (vault.AccountSummary, error) {
				asked++
				if fx.store.n != 0 {
					t.Errorf("%s: a secret was read before the question", c.name)
				}
				if !c.yes {
					return vault.AccountSummary{}, declined
				}
				return fx.filler.Accounts.AddSite(ctx, a, origin)
			},
		})
		answers := 0
		for _, op := range page.ops {
			if op == "answer" {
				answers++
			}
		}
		if asked != c.asked || answers != c.signs || (err == nil) != (c.signs == 1) || c.signs == 0 && fx.store.n != 0 {
			t.Errorf("%s: err = %v, asked %d times, %d answers, %d secret reads", c.name, err, asked, answers, fx.store.n)
		}
	}
	fx.browser.steps["origin"] = step{reply: scriptReply{Origin: "https://example.com"}}

	// A signed answer that got no reply may still arrive, so the error does not
	// say that nothing reached the page.
	page.rp, page.allowed, page.replaced, page.twice, page.busy = "", nil, false, false, true
	_, err = fx.filler.Fill(t.Context(), Options{Alias: "site", Only: []string{vault.FieldPasskey}, Approve: yes})
	wantError(t, err, acrederr.PageUnresponsive)
	if !strings.Contains(err.Error(), "check whether it signed in") || strings.Contains(err.Error(), "nothing") {
		t.Fatal(err)
	}
}

// onRegistration tells of the first wait for the registration lock. With early,
// the wait before that one, for a read, is over at once, as when it came before
// the other registration saved.
type onRegistration struct {
	vault.Store
	asked chan struct{}
	once  sync.Once
	early bool
}

func (s *onRegistration) LockRegistration(ctx context.Context) (func(), error) {
	if s.early {
		s.early = false
		return func() {}, nil
	}
	s.once.Do(func() { close(s.asked) })
	return s.Store.LockRegistration(ctx)
}

// A registration that runs between another's save and its answer would take the
// other's key, which no site confirmed, for the old one and put that back.
func TestOverlappingRegistrations(t *testing.T) {
	fx := newFixture(t)
	first := &pageWorld{fakeBrowser: fx.browser}
	fx.filler.Browser = first
	register := func(f *Filler) error {
		_, err := f.Fill(t.Context(), Options{
			Alias: "site", Only: []string{FieldNewPasskey},
			Authorize: func(vault.AccountSummary) error { return nil },
			Replace:   func(context.Context, vault.AccountSummary) error { return nil },
		})
		return err
	}
	credential := func() string {
		t.Helper()
		summary, err := fx.filler.Accounts.Lookup(t.Context(), "site")
		if err != nil {
			t.Fatal(err)
		}
		return string(summary.Passkey.CredentialID)
	}
	if err := register(fx.filler); err != nil {
		t.Fatal(err)
	}
	had := credential()

	// The second runs on a page of its own, and neither page confirms. With
	// early it reads the first one's key as the account's.
	first.odd = true
	for _, early := range []bool{false, true} {
		store := &onRegistration{Store: fx.filler.Accounts.Store, asked: make(chan struct{}), early: early}
		other := *fx.filler
		other.Accounts = &vault.Service{Store: store}
		other.Browser = &pageWorld{fakeBrowser: newFixture(t).browser, odd: true}
		second := make(chan error, 1)
		first.during = func() {
			go func() { second <- register(&other) }()
			<-store.asked
			// Long enough for a second call that does not wait to finish.
			select {
			case err := <-second:
				second <- err
			case <-time.After(100 * time.Millisecond):
			}
		}
		wants := []string{"was kept", "was kept"}
		if early {
			wants[1] = "another one than when this call began; check on the site"
		}
		for i, err := range []error{register(fx.filler), <-second} {
			wantError(t, err, acrederr.PasskeyRefused)
			if !strings.Contains(err.Error(), wants[i]) {
				t.Error(early, err)
			}
		}
		if credential() != had {
			t.Fatal(early, "the account holds a passkey that no site confirmed")
		}
	}
}

// A passkey that the store does not take back is left to the person, who can
// act only on an error that says what to do, also once the account is gone.
func TestPasskeyNotUndone(t *testing.T) {
	for _, tc := range []struct{ hadOne, removed, unread bool }{
		{}, {hadOne: true}, {removed: true}, {hadOne: true, removed: true},
		// Another account that cannot be read may be this one, renamed.
		{removed: true, unread: true}, {hadOne: true, removed: true, unread: true},
	} {
		hadOne := tc.hadOne
		fx := newFixture(t)
		page := &pageWorld{fakeBrowser: fx.browser}
		fx.filler.Browser = page
		register := func() error {
			_, err := fx.filler.Fill(t.Context(), Options{
				Alias: "site", Only: []string{FieldNewPasskey},
				Authorize: func(vault.AccountSummary) error { return nil },
				Replace:   func(context.Context, vault.AccountSummary) error { return nil },
			})
			return err
		}
		if hadOne {
			if err := register(); err != nil {
				t.Fatal(err)
			}
		}
		page.gone = true
		page.during = func() {
			if !tc.removed {
				fx.store.full = errors.New("disk full")
			} else if err := fx.filler.Accounts.Delete(t.Context(), "site"); err != nil {
				t.Fatal(err)
			}
			if tc.unread {
				if err := fx.store.Put(t.Context(), "damaged", []byte("{"), nil); err != nil {
					t.Fatal(err)
				}
			}
		}
		err := register()
		became := "went with the account"
		told := tc.removed && !tc.unread // that the account is gone
		switch {
		case !told && hadOne:
			became = "is lost"
		case !told:
			became = "could not be taken out"
		}
		for _, todo := range []string{became, "acred account add", "acred fill site --only new-passkey"} {
			if err == nil || !strings.Contains(err.Error(), todo) {
				t.Errorf("%+v: %v, want %q in it", tc, err, todo)
			}
		}
	}
}

// A fill that named no account says nothing of the failure's own text once the
// account was turned off for agents during the question, however that text
// holds the name.
func TestPasskeyOfADeniedAccountIsNotNamed(t *testing.T) {
	const alias = "payroll"
	fx := newFixture(t)
	page := &pageWorld{fakeBrowser: fx.browser}
	fx.filler.Browser = page
	accounts := fx.filler.Accounts
	for _, other := range []string{"site", "plain"} {
		if err := accounts.Delete(t.Context(), other); err != nil {
			t.Fatal(err)
		}
	}
	saved := vault.Account{Alias: alias, Password: testPassword, CreatedVia: vault.CreatedViaCLI}
	saved.Origins = []string{"https://example.com"}
	if err := accounts.Save(t.Context(), saved, false); err != nil {
		t.Fatal(err)
	}
	set := func(agents string) {
		t.Helper()
		summary, err := accounts.Lookup(t.Context(), alias)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := accounts.SetAgents(t.Context(), summary, agents); err != nil {
			t.Fatal(err)
		}
	}
	options := func(only string) Options {
		return Options{
			Only:      []string{only},
			Authorize: func(vault.AccountSummary) error { return nil },
			Replace:   func(context.Context, vault.AccountSummary) error { return nil },
		}
	}
	if _, err := fx.filler.Fill(t.Context(), options(FieldNewPasskey)); err != nil {
		t.Fatal(err)
	}
	unnamed := func(e *acrederr.Error) {
		t.Helper()
		data, err := json.Marshal([]any{e.Message, e.Details})
		if err != nil || strings.Contains(string(data), alias) {
			t.Errorf("failure = %s, %v", data, err)
		}
	}
	for _, only := range []string{vault.FieldPassword, vault.FieldPasskey, FieldNewPasskey} {
		set(vault.AgentsConfirm)
		opts := options(only)
		fx.browser.steps["detect"] = step{reply: scriptReply{Filled: []string{only}}}
		opts.Approve = func(context.Context, vault.AccountSummary, string, string) error {
			set(vault.AgentsDeny)
			return &acrederr.Error{
				Code: acrederr.NotPermitted, Message: "run acred fill " + alias + ", or remove '" + alias + "'",
				Details: map[string]any{"advice": "acred account rm " + alias},
				Err:     errors.New(alias),
			}
		}
		_, err := fx.filler.Fill(t.Context(), opts)
		e := wantError(t, err, acrederr.NotPermitted)
		unnamed(e)
		if cause := errors.Unwrap(e); cause != nil {
			t.Errorf("cause = %v", cause)
		}
	}
	// What became of the keys is still said.
	set(vault.AgentsConfirm)
	opts := options(FieldNewPasskey)
	opts.Approve = func(context.Context, vault.AccountSummary, string, string) error { return nil }
	page.gone, page.during = true, func() { set(vault.AgentsDeny) }
	_, err := fx.filler.Fill(t.Context(), opts)
	e := wantError(t, err, acrederr.PasskeyRefused)
	unnamed(e)
	if !strings.Contains(e.Message, "old passkey was kept") {
		t.Errorf("message = %q", e.Message)
	}
}

// A passkey added or signed in with for an account that is turned off for agents
// while the page takes the answer is reported, without the name.
func TestPasskeyAccountDeniedAfterTheAnswer(t *testing.T) {
	fx := newFixture(t)
	page := &pageWorld{fakeBrowser: fx.browser}
	fx.filler.Browser = page
	accounts := fx.filler.Accounts
	if err := accounts.Delete(t.Context(), "site"); err != nil {
		t.Fatal(err)
	}
	set := func(agents string) {
		t.Helper()
		summary, err := accounts.Lookup(t.Context(), "plain")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := accounts.SetAgents(t.Context(), summary, agents); err != nil {
			t.Fatal(err)
		}
	}
	page.during = func() { set(vault.AgentsDeny) }
	for _, only := range []string{FieldNewPasskey, vault.FieldPasskey} {
		set(vault.AgentsAllow)
		result, err := fx.filler.Fill(t.Context(), Options{
			Only:      []string{only},
			Authorize: func(vault.AccountSummary) error { return nil },
		})
		if err != nil || result.Alias != "" || result.AliasWithheld == "" || result.Passkey.Status == PasskeyWaiting {
			t.Errorf("%s = %+v, %v", only, result, err)
			t.Errorf("%s = %+v, %v", only, result, err)
		}
	}
}

// keeping fails each save as the Linux store can, after it or without knowing.
type keeping struct {
	vault.Store
	fail   func() error
	writes bool // an unsettled save is written too
}

func (k *keeping) Put(ctx context.Context, alias string, metadata, secret []byte) error {
	if k.fail == nil {
		return k.Store.Put(ctx, alias, metadata, secret)
	}
	err := k.fail()
	if errors.Is(err, vault.ErrSaved) || k.writes {
		if put := k.Store.Put(context.WithoutCancel(ctx), alias, metadata, secret); put != nil {
			return put
		}
	}
	return err
}

// A write after an unconfirmed answer that took, although the store failed, must
// not be reported as failed, and one that may yet take not as failed for sure.
// An agent that named no account, told of it once the account was turned off,
// is told as much and no name.
func TestPasskeyPutBackStoreFailure(t *testing.T) {
	for _, tc := range []struct {
		hadOne    bool
		cause     error
		says, not string
	}{
		{true, vault.ErrSaved, "was kept", "lost"},
		{true, vault.ErrUnsettled, "may be lost", "is lost"},
		{false, vault.ErrSaved, "was taken out", "could not"},
		{false, vault.ErrUnsettled, "may not have been taken out", "could not"},
	} {
		for _, named := range []string{"payroll", ""} {
			fx := newFixture(t)
			page := &pageWorld{fakeBrowser: fx.browser}
			fx.filler.Browser = page
			store := &keeping{Store: fx.filler.Accounts.Store}
			fx.filler.Accounts.Store = store
			accounts := fx.filler.Accounts
			for _, other := range []string{"site", "plain"} {
				if err := accounts.Delete(t.Context(), other); err != nil {
					t.Fatal(err)
				}
			}
			saved := vault.Account{Alias: "payroll", Password: testPassword, CreatedVia: vault.CreatedViaCLI}
			saved.Origins = []string{"https://example.com"}
			if err := accounts.Save(t.Context(), saved, false); err != nil {
				t.Fatal(err)
			}
			register := func(alias string) error {
				_, err := fx.filler.Fill(t.Context(), Options{
					Alias: alias, Only: []string{FieldNewPasskey},
					Authorize: func(vault.AccountSummary) error { return nil },
					Replace:   func(context.Context, vault.AccountSummary) error { return nil },
				})
				return err
			}
			if tc.hadOne {
				if err := register("payroll"); err != nil {
					t.Fatal(err)
				}
			}
			page.gone = true
			page.during = func() {
				summary, err := accounts.Lookup(t.Context(), "payroll")
				if err == nil && named == "" {
					_, err = accounts.SetAgents(t.Context(), summary, vault.AgentsDeny)
				}
				if err != nil {
					t.Fatal(err)
				}
				store.fail = func() error {
					return &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "payroll store", Err: tc.cause}
				}
			}
			err := register(named)
			if err == nil || !strings.Contains(err.Error(), tc.says) || strings.Contains(err.Error(), tc.not) ||
				strings.Contains(err.Error(), "payroll") == (named == "") {
				t.Errorf("had one = %v, %v, named %q: %v", tc.hadOne, tc.cause, named, err)
			}
		}
	}
}

// A first save of a key that was written goes on to the page, also when it took
// the rest of the call. One of which that is not known is not given to the page,
// and the passkey that was there stays in use, or is said to may be lost.
func TestPasskeyFirstSaveStoreFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		hadOne, writes, late, again bool // again fails the save that puts back
		cause                       error
		says                        string // empty is an answered page
		meanwhile                   string // what another does while the first save fails
	}{
		"saved":                      {hadOne: true, cause: vault.ErrSaved},
		"saved, late":                {hadOne: true, late: true, cause: vault.ErrSaved},
		"first saved, late":          {late: true, cause: vault.ErrSaved},
		"unsettled, written":         {hadOne: true, writes: true, cause: vault.ErrUnsettled, says: "was kept"},
		"unsettled, unwritten":       {hadOne: true, cause: vault.ErrUnsettled, says: "was kept"},
		"unsettled, late":            {hadOne: true, writes: true, late: true, cause: vault.ErrUnsettled, says: "was kept"},
		"first unsettled":            {writes: true, cause: vault.ErrUnsettled, says: "saved again without a new passkey"},
		"not put back":               {hadOne: true, writes: true, again: true, cause: vault.ErrUnsettled, says: "may be lost"},
		"first unsettled, unwritten": {cause: vault.ErrUnsettled, says: "saved again without a new passkey"},
		// A store that does not show the save says nothing of the account.
		"unsettled, removed":       {hadOne: true, meanwhile: "remove", cause: vault.ErrUnsettled, says: "the account is gone"},
		"first unsettled, removed": {meanwhile: "remove", cause: vault.ErrUnsettled, says: `no account has the name "plain"`},
		// Without an older passkey that cannot be told from a removal.
		"first unsettled, renamed": {meanwhile: "rename", cause: vault.ErrUnsettled, says: "renamed or removed"},
		"unsettled, renamed":       {hadOne: true, meanwhile: "rename", cause: vault.ErrUnsettled, says: `"moved" was kept`},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t)
			page := &pageWorld{fakeBrowser: fx.browser}
			fx.filler.Browser = page
			store := &keeping{Store: fx.filler.Accounts.Store, writes: tc.writes}
			fx.filler.Accounts.Store = store
			register := func() (Result, error) {
				opts := Options{
					Alias: "plain", Only: []string{FieldNewPasskey},
					Authorize: func(vault.AccountSummary) error { return nil },
					Replace:   func(context.Context, vault.AccountSummary) error { return nil },
				}
				if tc.late {
					opts.Deadline = time.Now().Add(time.Second)
					opts.Approve = func(context.Context, vault.AccountSummary, string, string) error { return nil }
				}
				return fx.filler.Fill(t.Context(), opts)
			}
			name := "plain"
			key := func() []byte {
				t.Helper()
				summary, err := fx.filler.Accounts.Lookup(t.Context(), name)
				if err != nil {
					t.Fatal(err)
				}
				if summary.Passkey == nil {
					return nil
				}
				return summary.Passkey.CredentialID
			}
			if tc.hadOne {
				if _, err := register(); err != nil {
					t.Fatal(err)
				}
			}
			if tc.late {
				summary, err := fx.filler.Accounts.Lookup(t.Context(), "plain")
				if err == nil {
					_, err = fx.filler.Accounts.SetAgents(t.Context(), summary, vault.AgentsConfirm)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			before := key()
			page.ops = nil
			store.fail = func() error {
				if !tc.again {
					store.fail = nil
				}
				if tc.late {
					time.Sleep(1100 * time.Millisecond)
				}
				// Past the service, whose save lock is held here.
				ctx := context.WithoutCancel(t.Context())
				if tc.meanwhile == "rename" {
					name = "moved"
					meta, sec, err := store.Get(ctx, "plain")
					if err == nil {
						err = store.Store.Put(ctx, name, meta, sec)
					}
					if err != nil {
						t.Error(err)
					}
				}
				if tc.meanwhile != "" {
					if err := store.Delete(ctx, "plain"); err != nil {
						t.Error(err)
					}
				}
				return &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "the store's words", Err: tc.cause}
			}
			result, err := register()
			if tc.says == "" {
				if err != nil || result.Passkey == nil || !slices.Contains(page.ops, "answer") || bytes.Equal(key(), before) {
					t.Fatalf("register = %+v, %v, %v", result, err, page.ops)
				}
				return
			}
			// What the store said of the first save holds only if nothing was saved after it.
			if err == nil || !strings.Contains(err.Error(), tc.says) ||
				strings.Contains(err.Error(), "the store's words") != (tc.again || tc.meanwhile == "remove" ||
					tc.meanwhile != "" && !tc.hadOne) ||
				slices.Contains(page.ops, "answer") || !slices.Contains(page.ops, "refuse") {
				t.Fatalf("register: %v, %v", err, page.ops)
			}
			// Adding it again before looking for it could make a second account.
			if tc.meanwhile != "" && !tc.hadOne && strings.Contains(err.Error(), "no longer shows") {
				t.Fatalf("advice = %v", err)
			}
			if tc.meanwhile == "remove" {
				if strings.Contains(err.Error(), "that was saved") || strings.Contains(err.Error(), "was kept") {
					t.Fatalf("claims of a removed account: %v", err)
				}
				if _, err := fx.filler.Accounts.Lookup(t.Context(), "plain"); !acrederr.IsCode(err, acrederr.UnknownAccount) {
					t.Fatalf("the removed account is back: %v", err)
				}
				return
			}
			if !tc.again && !bytes.Equal(key(), before) {
				t.Fatalf("the passkey that was there is not in use: %v", err)
			}
		})
	}
}
