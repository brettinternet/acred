package fill

import (
	"encoding/json"
	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/vault"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakePage is a page that comes after a submit.
type fakePage struct {
	origin string // empty is the account's
	detect scriptReply
	same   bool // in the document of the page before
}

// turn goes to the next page.
func (b *fakeBrowser) turn() {
	page := b.later[0]
	b.later = b.later[1:]
	if b.later == nil {
		b.later = []fakePage{}
	}
	if page.origin == "" {
		page.origin = "https://example.com"
	}
	b.steps["origin"] = step{reply: scriptReply{Origin: page.origin}}
	b.steps["detect"] = step{reply: page.detect}
	// The submit is still answered by the document that is leaving.
	if !page.same {
		b.steps["left"] = step{err: ErrGone}
		b.steps["ready"] = step{}
		b.left = false
	}
}

func shows(fields ...string) fakePage { return fakePage{detect: scriptReply{Filled: fields}} }

// TestFollowsASignIn guards what a sign-in may send to the pages after the
// first: each secret once, to the account's sites alone.
func TestFollowsASignIn(t *testing.T) {
	tests := []struct {
		name  string
		first []string
		later []fakePage
		// person is a fill that a person started.
		person bool
		ended  string
		steps  int
		// fills is how often the page was written to, which is how often a secret
		// may have left.
		fills int
	}{
		{
			name: "three pages", first: []string{"username"},
			later: []fakePage{shows("password"), shows("totp")},
			ended: EndedDone, steps: 3, fills: 3,
		},
		{
			name: "a refused password is not sent again", first: []string{"username", "password"},
			later: []fakePage{shows("username", "password")},
			ended: EndedAskedAgain, steps: 1, fills: 1,
		},
		{
			name: "nor with a code asked for beside it", first: []string{"password"},
			later: []fakePage{shows("password", "totp")},
			ended: EndedAskedAgain, steps: 1, fills: 1,
		},
		{
			name: "a page that kept the password field", first: []string{"username", "password"},
			later: []fakePage{{same: true, detect: scriptReply{Filled: []string{"username", "password"}, Stale: true}}},
			ended: EndedAskedAgain, steps: 1, fills: 1,
		},
		{
			name: "a username page that is still there", first: []string{"username"},
			later: []fakePage{{same: true, detect: scriptReply{Filled: []string{"username"}, Stale: true}}},
			ended: EndedDone, steps: 1, fills: 1,
		},
		{
			name: "another site", first: []string{"username"},
			later: []fakePage{{origin: "https://evil.example", detect: scriptReply{Filled: []string{"password"}}}},
			ended: EndedOtherSite, steps: 1, fills: 1,
		},
		{
			name: "another host of the website, which a person does not see", first: []string{"username"},
			later:  []fakePage{{origin: "https://evil.example.com", detect: scriptReply{Filled: []string{"password"}}}},
			person: true, ended: EndedOtherSite, steps: 1, fills: 1,
		},
		{
			name: "a username alone after the password", first: []string{"password"},
			later: []fakePage{shows("username")},
			ended: EndedDone, steps: 1, fills: 1,
		},
		{
			name: "a connection lost after the code", first: []string{"password", "totp"},
			later: []fakePage{{origin: "null"}},
			ended: EndedFailed, steps: 1, fills: 1,
		},
		{
			name: "a field to choose", first: []string{"username"},
			later: []fakePage{{detect: scriptReply{Code: "ambiguous_field"}}},
			ended: EndedUnclear, steps: 1, fills: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			fx.browser.steps["detect"] = step{reply: scriptReply{Filled: tc.first}}
			fx.browser.later = tc.later
			result, err := fx.filler.Fill(t.Context(), Options{Alias: "site", Person: tc.person})
			if err != nil {
				t.Fatal(err)
			}
			fills := 0
			for _, op := range fx.browser.ops {
				if op == "fill" {
					fills++
				}
			}
			if result.Ended != tc.ended || result.Steps != tc.steps || fills != tc.fills || !result.Submitted {
				t.Fatalf("result = %+v, %d fills, ops %v", result, fills, fx.browser.ops)
			}
		})
	}
}

// An account with nothing left to give is not looked at again, so a sign-in of
// one takes no longer than a fill.
func TestStopsWithNothingLeft(t *testing.T) {
	fx := newFixture(t)
	result, err := fx.filler.Fill(t.Context(), Options{Alias: "plain"})
	if err != nil || result.Ended != EndedDone || slices.Contains(fx.browser.ops, "ready") {
		t.Fatalf("result = %+v, %v, ops %v", result, err, fx.browser.ops)
	}
}

// A code whose turn comes after the call has to have ended is not reserved, and
// the submitted step stays a success.
func TestNoCodeAfterTheDeadline(t *testing.T) {
	fx := newFixture(t)
	// The step after this one begins 30s from now.
	fx.filler.Queue.Margin = time.Minute
	fx.browser.later = []fakePage{shows("totp")}
	result, err := fx.filler.Fill(t.Context(), Options{Alias: "site", Deadline: time.Now().Add(10 * time.Second)})
	if err != nil || result.Ended != EndedOutOfTime || !result.Submitted || markers(t, fx.cache) != 0 || fx.browser.code != "" {
		t.Fatalf("result = %+v, %v", result, err)
	}
}

// markers counts the TOTP steps taken.
func markers(t *testing.T, dir string) (n int) {
	t.Helper()
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// What was settled for a fill holds for the later pages too.
func TestLaterPages(t *testing.T) {
	// The account is denied between the pages: an agent that named none is told
	// its name nowhere.
	t.Run("denied", func(t *testing.T) {
		fx := newFixture(t)
		accounts := fx.filler.Accounts
		for _, alias := range []string{"site", "plain"} {
			if err := accounts.Delete(t.Context(), alias); err != nil {
				t.Fatal(err)
			}
		}
		account := vault.Account{
			Alias: "zebra", Origins: []string{"https://example.com"}, Username: "ann", Password: testPassword,
			CreatedVia: vault.CreatedViaCLI,
		}
		if err := accounts.Save(t.Context(), account, false); err != nil {
			t.Fatal(err)
		}
		fx.browser.steps["detect"] = step{reply: scriptReply{Filled: []string{"username"}}}
		fx.browser.later = []fakePage{shows("password")}
		fx.browser.during = map[string]func(){"ready": func() {
			summary, err := accounts.Lookup(t.Context(), "zebra")
			if err == nil {
				_, err = accounts.SetAgents(t.Context(), summary, vault.AgentsDeny)
			}
			if err != nil {
				t.Error(err)
			}
		}}
		result, err := fx.filler.Fill(t.Context(), Options{})
		out, _ := json.Marshal(result)
		if err != nil || result.AliasWithheld == "" || result.Refusal == nil || strings.Contains(string(out), "zebra") {
			t.Fatalf("result = %s, %v", out, err)
		}
	})
	// A caller must not think that the password of a later page was never sent.
	t.Run("no answer to a submit", func(t *testing.T) {
		fx := newFixture(t)
		fx.browser.steps["detect"] = step{reply: scriptReply{Filled: []string{"username"}}}
		fx.browser.later = []fakePage{shows("password")}
		fx.browser.during = map[string]func(){"ready": func() { fx.browser.steps["submit"] = step{hang: true} }}
		result, err := fx.filler.Fill(t.Context(), Options{Alias: "site"})
		r := result.Refusal
		if err != nil || result.Ended != EndedFailed || r == nil || r.Code != acrederr.PageUnresponsive ||
			!slices.Equal(r.Filled, []string{"password"}) || !strings.Contains(r.Message, mayHaveSubmitted) ||
			r.Details["submitted"] != nil {
			t.Fatalf("result = %+v, %+v, %v", result, r, err)
		}
	})
}
