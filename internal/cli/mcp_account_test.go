package cli

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/vault"
)

// --account keeps an agent from filling, seeing, or making any other account.
func TestMCPAccountGlobs(t *testing.T) {
	h := newHarness(t)
	const site = "https://example.com"
	h.add(t, "dev-a", site, "")
	h.add(t, "prod", site, testSeed)
	h.run(t, ExitOK, "account", "edit", "prod", "--agents", "deny")
	h.add(t, "prod-open", site, "")
	// Nor is one that acred cannot read told of.
	if err := h.store.Put(context.Background(), "prod-broken", []byte("{}"), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	s := serveMCP(t, h.deps, "--account", "dev-*", "--account", "ci", "--allow-save", "*", "--allow-overwrite")

	for _, args := range []map[string]any{nil, {"url": site}} {
		if got := s.call(t, false, "list_accounts", args); !strings.Contains(got, `"dev-a"`) || strings.Contains(got, "prod") {
			t.Errorf("list_accounts %v = %s", args, got)
		}
	}
	// The others make dev-a neither ambiguous nor one of several.
	for _, args := range []map[string]any{{}, {"target": "P1"}} {
		if got := s.call(t, false, "fill", args); !strings.Contains(got, `"alias":"dev-a"`) {
			t.Errorf("fill %v = %s", args, got)
		}
	}
	// A name outside is refused alike, whether or not an account has it.
	for _, only := range [][]string{nil, {"password"}, {"passkey"}, {"new-passkey"}, {"a-field"}} {
		var refusals []errorPayload
		for _, alias := range []string{"prod", "prod-open", "prod-broken", "prod-none"} {
			args := map[string]any{"alias": alias}
			if only != nil {
				args["only"] = only
			}
			e := s.fail(t, "fill", args)
			e.Message = strings.ReplaceAll(e.Message, alias, "NAME")
			if e.Details["alias"] != alias {
				t.Errorf("fill %v details = %v", args, e.Details)
			}
			delete(e.Details, "alias")
			refusals = append(refusals, e)
		}
		for _, e := range refusals {
			if e.Code != acrederr.NotPermitted || !reflect.DeepEqual(e, refusals[0]) {
				t.Errorf("fill only=%v = %+v", only, refusals)
				break
			}
		}
	}

	// Nor on another host of the website: one outside is not picked though the
	// page is on its very site, and is neither asked about nor named.
	const gist = "https://gist.example.com"
	h.prompt.replaceSame = "n"
	h.add(t, "prod-gist", gist, "")
	h.onHost(gist)
	for _, args := range []map[string]any{{}, {"target": "P1"}} {
		// With no way to ask, and then with a no.
		for _, confirmer := range []*answers{nil, {}} {
			h.deps.Confirmer = nil
			want := acrederr.OriginNotAllowed
			if confirmer != nil {
				h.deps.Confirmer, want = confirmer, acrederr.NotPermitted
			}
			e := serveMCP(t, h.deps, "--account", "dev-*").fail(t, "fill", args)
			if text := fmt.Sprint(e); e.Code != want || !strings.Contains(text, "dev-a") || strings.Contains(text, "prod") {
				t.Errorf("fill %v = %+v", args, e)
			}
			if confirmer != nil && (len(confirmer.asked) != 1 || confirmer.asked[0].Alias != "dev-a") {
				t.Errorf("fill %v asked %+v", args, confirmer.asked)
			}
		}
	}
	h.deps.Confirmer = nil
	h.onHost(site)

	before, err := h.store.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, alias := range []string{"prod", "prod-open", "prod-new"} {
		if e := s.fail(t, "save_account", saveArgs(alias, site)); e.Code != acrederr.NotPermitted {
			t.Errorf("save_account %s = %+v", alias, e)
		}
	}
	if after, err := h.store.List(t.Context()); err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("a refused save changed the accounts: %v", err)
	}
	if _, err := (&vault.Service{Store: h.store}).Lookup(t.Context(), "prod-new"); !acrederr.IsCode(err, acrederr.UnknownAccount) {
		t.Errorf("prod-new: %v", err)
	}
	s.call(t, false, "save_account", saveArgs("ci", "https://ci.example.com"))

	for _, glob := range []string{"dev-[", ""} {
		h.run(t, ExitUsage, "mcp", "--account", glob)
	}
}
