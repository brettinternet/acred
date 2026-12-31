package fill

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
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
	if op == "answer" && m.p.during != nil {
		m.p.during()
	}
	gone := op == "answer" && m.p.gone
	reply := passkeyReply{Gone: &gone}
	if op == "answer" && m.p.odd {
		reply.Gone = nil
	}
	if op == "wait" {
		reply.Requests = []passkeyRequest{{ID: 1, RP: m.p.rp, Challenge: "Y2hhbGxlbmdl", User: "dXNlcg"}}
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
			Approve:   func(context.Context, vault.AccountSummary, string) error { return approve },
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
		Approve:   func(context.Context, vault.AccountSummary, string) error { return nil },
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
