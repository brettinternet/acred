package cli

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	saved     = "https://example.com"
	elsewhere = "https://gist.example.com"
)

// onHost puts the one tab, and what its page says of itself, on a site.
func (h *harness) onHost(site string) {
	h.browser.pages = []fill.Page{{ID: "P1", URL: site + "/login"}}
	h.browser.origin = site
}

func (h *harness) account(t *testing.T, alias string) vault.Account {
	t.Helper()
	accounts := &vault.Service{Store: h.store}
	summary, err := accounts.Lookup(t.Context(), alias)
	if err != nil {
		t.Fatal(err)
	}
	account, err := accounts.Reveal(t.Context(), summary)
	if err != nil {
		t.Fatal(err)
	}
	return account
}

// An agent on another host of the website gets nothing without an approval.
func TestAnotherHostOfTheWebsiteNeedsApproval(t *testing.T) {
	calls := []map[string]any{{"alias": "work"}, {}, {"target": "P1"}, {"alias": "work", "target": "P1"}}
	commands := [][]string{{"fill", "work"}, {"fill"}, {"fill", "--target", "P1"}, {"fill", "work", "--target", "P1"}}
	for _, agents := range []string{vault.AgentsAllow, vault.AgentsConfirm} {
		t.Run(agents, func(t *testing.T) {
			h := newHarness(t)
			ran := h.withCommand(t, "work", saved, agents)
			h.onHost(elsewhere)
			h.guardSecrets(t)

			// With no way to ask.
			s := serveMCP(t, h.deps)
			for _, args := range calls {
				e := s.fail(t, "fill", args)
				if e.Code != acrederr.OriginNotAllowed || !strings.Contains(e.Message, "same website") ||
					!strings.Contains(e.Details["advice"].(string), "--site "+vault.ShellQuote(elsewhere)) {
					t.Errorf("fill %v = %+v", args, e)
				}
			}
			for _, args := range commands {
				if out, _ := h.run(t, ExitError, append([]string{"--json"}, args...)...); !strings.Contains(out, acrederr.OriginNotAllowed) {
					t.Errorf("%v = %s", args, out)
				}
			}

			// A no is asked for once by a server.
			no := &answers{}
			h.deps.Confirmer = no
			s = serveMCP(t, h.deps)
			for _, args := range calls {
				if e := s.fail(t, "fill", args); e.Code != acrederr.NotPermitted {
					t.Errorf("fill %v = %+v", args, e)
				}
			}
			want := []confirm.Change{{Operation: confirm.AddSite, Alias: "work", Origins: []string{elsewhere}}}
			if !reflect.DeepEqual(no.asked, want) {
				t.Errorf("asked %+v", no.asked)
			}
			for _, args := range commands {
				no.asked = nil
				h.run(t, ExitError, args...)
				if !reflect.DeepEqual(no.asked, want) {
					t.Errorf("%v asked %+v", args, no.asked)
				}
			}
			h.untouched(t, ran)
		})
	}
}

// A yes adds the one site, once, and changes nothing else.
func TestApprovalAddsOneSite(t *testing.T) {
	for _, agents := range []string{vault.AgentsAllow, vault.AgentsConfirm} {
		t.Run(agents, func(t *testing.T) {
			h := newHarness(t)
			h.add(t, "work", saved, testSeed)
			if agents == vault.AgentsConfirm {
				h.run(t, ExitOK, "account", "edit", "work", "--agents", agents)
			}
			before := h.account(t, "work")
			h.onHost(elsewhere)
			yes := &answers{yes: true}
			h.deps.Confirmer = yes
			s := serveMCP(t, h.deps)
			s.call(t, false, "fill", map[string]any{"alias": "work"})
			if len(yes.asked) != 1 {
				t.Errorf("asked %+v", yes.asked)
			}
			after := h.account(t, "work")
			before.Origins = []string{saved, elsewhere}
			before.Match = map[string]string{elsewhere: vault.MatchHost}
			before.SavedAt = after.SavedAt
			if !reflect.DeepEqual(after, before) {
				t.Errorf("account = %+v, want %+v", after, before)
			}
			h.deps.Confirmer = nil
			h.onHost("https://evil.example.com")
			s = serveMCP(t, h.deps)
			if e := s.fail(t, "fill", map[string]any{"alias": "work"}); e.Code != acrederr.OriginNotAllowed {
				t.Errorf("another host = %+v", e)
			}
		})
	}
}

// What changed, or left, while the person was asked is not filled.
func TestAccountOrPageMovedDuringTheQuestion(t *testing.T) {
	h := newHarness(t)
	h.add(t, "work", saved, "")
	h.onHost(elsewhere)
	h.deps.Confirmer = &answers{yes: true, during: func() {
		h.run(t, ExitOK, "account", "edit", "work", "--agents", "deny")
	}}
	s := serveMCP(t, h.deps)
	if e := s.fail(t, "fill", map[string]any{"alias": "work"}); e.Code != acrederr.NotPermitted {
		t.Errorf("fill = %+v", e)
	}
	if got := h.account(t, "work"); len(got.Origins) != 1 {
		t.Errorf("sites = %v", got.Origins)
	}
}

// Only the setting lets an agent on another host without a question, and choosing
// it is asked about by the domain.
func TestWebsiteForAgents(t *testing.T) {
	h := newHarness(t)
	h.add(t, "work", saved, "")
	no := &answers{}
	h.deps.Confirmer = no
	h.run(t, ExitError, "account", "edit", "work", "--site", saved, "--match", "website-agents")
	want := []confirm.Change{{Operation: confirm.SetWebsite, Alias: "work", Origins: []string{"example.com"}}}
	if !reflect.DeepEqual(no.asked, want) || h.account(t, "work").Match != nil {
		t.Fatalf("asked %+v, match %v", no.asked, h.account(t, "work").Match)
	}
	// Nor by saving it again, which asks too.
	h.prompt.answers = []string{"ann", testPassword, ""}
	h.prompt.replaceSame = "n"
	h.run(t, ExitError, "account", "add", "other", "--site", saved, "--match", "website-agents")
	if _, err := (&vault.Service{Store: h.store}).Lookup(t.Context(), "other"); err == nil {
		t.Fatal("a refused account was saved")
	}
	yes := &answers{yes: true}
	h.deps.Confirmer = yes
	h.run(t, ExitOK, "account", "edit", "work", "--site", saved, "--match", "website-agents")
	h.deps.Confirmer = nil

	s := serveMCP(t, h.deps)
	got := s.call(t, false, "list_accounts", map[string]any{"url": elsewhere})
	if !strings.Contains(got, `"origins":["https://example.com","https://*.example.com"]`) || strings.Contains(got, "match") {
		t.Errorf("list_accounts = %s", got)
	}
	h.onHost(elsewhere)
	s.call(t, false, "fill", map[string]any{"alias": "work"})
	s.call(t, false, "fill", nil)
	for _, other := range []string{"https://example.org", "http://gist.example.com", "https://gist.example.com:8443"} {
		h.onHost(other)
		if e := s.fail(t, "fill", map[string]any{"alias": "work", "target": "P1"}); e.Code != acrederr.OriginNotAllowed {
			t.Errorf("%s = %+v", other, e)
		}
	}
	// Going back takes no approval.
	h.run(t, ExitOK, "account", "edit", "work", "--site", saved, "--match", "host")
	h.onHost(elsewhere)
	h.deps.Confirmer = &answers{yes: true}
	s = serveMCP(t, h.deps)
	if e := s.fail(t, "fill", map[string]any{"alias": "work"}); e.Code != acrederr.OriginNotAllowed {
		t.Errorf("host only = %+v", e)
	}
	h.run(t, ExitUsage, "account", "edit", "work", "--site", "https://gist.example.com", "--match", "host")
}

// A person's fill takes the account of the very site before one of the website.
func TestPersonFillsTheExactAccountFirst(t *testing.T) {
	h := newHarness(t)
	h.add(t, "root", saved, "")
	h.prompt.replaceSame = "n"
	h.add(t, "gist", elsewhere, "")
	h.onHost(elsewhere)
	result, err := operations{h.deps, tuiGrant}.fill(t.Context(), h.deps.bound(Binding{}), fill.Options{TargetID: "P1"})
	if err != nil || result.Alias != "gist" {
		t.Fatalf("fill = %+v, %v", result, err)
	}
}

// The account that has the username is offered, and keeps its sites.
func TestAddOffersTheSameUsername(t *testing.T) {
	h := newHarness(t)
	h.prompt.answers = []string{"ann", testSeed, "1234"}
	restore := h.approveSaves()
	others := []string{"https://one.test", "https://two.test", "https://three.test", "https://four.test"}
	args := []string{"account", "add", "work", "--site", saved, "--field", "tenant=acme", "--secret-field", "pin",
		"--password-command", "echo from-command"}
	for _, site := range others {
		args = append(args, "--site", site)
	}
	h.run(t, ExitOK, args...)
	restore()
	// Asked either way, it says the rule and names what it can, and no value.
	const byName = `Account "work" exists. Everything you do not give again is removed, including TOTP`
	asks := func(want string) {
		t.Helper()
		if !slices.Contains(h.prompt.prompts, want) {
			t.Errorf("asked %q, want %q", h.prompt.prompts, want)
		}
	}
	// By name, the sites not given again are named too, a few of them.
	const fields = `, the fields "pin" and "tenant"`
	h.prompt.prompts, h.prompt.answers = nil, []string{"n"}
	h.run(t, ExitError, "account", "add", "work", "--site", saved)
	asks(byName + fields +
		", and the sites https://one.test, https://two.test, https://three.test, and 1 more. Replace it? [y/N] ")
	// With no --site, it asks once it has one.
	h.prompt.prompts, h.prompt.answers = nil, []string{others[0], "n"}
	h.run(t, ExitError, "account", "add", "work")
	asks(byName + fields +
		", and the sites https://example.com, https://two.test, https://three.test, and 1 more. Replace it? [y/N] ")
	if h.prompt.prompts[0] != "Site: " || len(h.prompt.prompts) != 2 {
		t.Errorf("asked %q", h.prompt.prompts)
	}
	// What the command line gives again is not named as removed.
	h.prompt.prompts, h.prompt.answers = nil, []string{"n"}
	again := []string{"account", "add", "work", "--field", "pin=1", "--secret-field", "tenant", "--totp-command", "echo x"}
	for _, site := range append(others, saved) {
		again = append(again, "--site", site)
	}
	h.run(t, ExitError, again...)
	asks(`Account "work" exists. Everything you do not give again is removed. Replace it? [y/N] `)
	h.prompt.prompts, h.prompt.answers, h.prompt.replaceSame = nil, []string{"ann", testPassword + "2", ""}, "y"
	h.run(t, ExitOK, "account", "add", "second", "--site", elsewhere)
	// The offer keeps every site.
	asks(`Account "work" has this username on this website. It keeps its sites; everything else ` +
		`you do not give again is removed, including TOTP and the fields "pin" and "tenant". Replace it instead? [y/N] `)
	got := h.account(t, "work")
	if got.Password != testPassword+"2" || !reflect.DeepEqual(got.Origins, slices.Concat([]string{saved}, others, []string{elsewhere})) {
		t.Fatalf("account = %+v %v", got, got.Origins)
	}
	if _, err := (&vault.Service{Store: h.store}).Lookup(t.Context(), "second"); err == nil {
		t.Fatal("a second account was saved")
	}
	// The question leaves out a secret field named again, so its prompt says what
	// an empty answer does.
	h.prompt.answers = []string{"y", "ann", testPassword, ""}
	h.run(t, ExitOK, "account", "add", "work", "--site", saved, "--field", "tenant=acme")
	h.prompt.prompts, h.prompt.answers = nil, []string{"y", "ann", testPassword, "", "", ""}
	h.run(t, ExitOK, "account", "add", "work", "--site", saved, "--secret-field", "tenant", "--secret-field", "pin")
	asks("tenant (empty to remove): ")
	asks("pin (empty to skip): ")
}
