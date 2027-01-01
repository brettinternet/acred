package vault

import (
	"slices"
	"testing"
)

// A mistake here lets a password, or an agent, onto a host it was not meant for.
func TestFit(t *testing.T) {
	const (
		github = "https://github.com"
		gist   = "https://gist.github.com"
	)
	for _, test := range []struct {
		site, choice, page string
		person, agent      Fit
	}{
		{github, "", github, FitExact, FitExact},
		{github, "", gist, FitWebsite, FitAsk},
		{gist, "", github, FitWebsite, FitAsk},
		{github, "", "https://a.b.github.com", FitWebsite, FitAsk},
		{github, MatchHost, gist, FitNone, FitHost},
		{github, MatchWebsiteAgents, gist, FitWebsite, FitWebsite},
		// A choice from a build that knows more is the narrowest.
		{github, "anywhere", gist, FitNone, FitHost},
		{github, MatchWebsiteAgents, "https://gitlab.com", FitNone, FitNone},
		{github, MatchWebsiteAgents, "https://github.com.evil.com", FitNone, FitNone},
		{github, MatchWebsiteAgents, "http://gist.github.com", FitNone, FitNone},
		{github, MatchWebsiteAgents, "https://gist.github.com:8443", FitNone, FitNone},
		{"https://github.com:8443", "", gist, FitNone, FitNone},
		{"https://a.github.io", "", "https://b.github.io", FitNone, FitNone},
		{"https://github.io", "", "https://b.github.io", FitNone, FitNone},
		{"https://app.localhost", "", "https://other.app.localhost", FitNone, FitNone},
		{"https://10.0.0.1", "", "https://11.0.0.1", FitNone, FitNone},
		{"https://*.preview.example.com", "", "https://example.com", FitNone, FitNone},
	} {
		origins, rules, err := parseOrigins([]string{test.site}, true)
		if err != nil {
			t.Fatal(err)
		}
		meta := AccountSummary{Origins: origins, rules: rules}
		if test.choice != "" {
			stored := `{"origins":["` + test.site + `"],"created_via":"cli","saved_at":"2026-01-01T00:00:00Z",` +
				`"match":{"` + test.site + `":"` + test.choice + `"}}`
			if meta, err = decodeSummary("a", []byte(stored)); err != nil {
				t.Fatal(err)
			}
		}
		if person, agent := meta.Fit(test.page, true), meta.Fit(test.page, false); person != test.person || agent != test.agent {
			t.Errorf("%s %q on %s: person %d agent %d, want %d %d",
				test.site, test.choice, test.page, person, agent, test.person, test.agent)
		}
	}
}

// A replacement must not widen a site that was narrowed, nor ask for nothing.
func TestSaveKeepsTheChoiceOfASite(t *testing.T) {
	s := &Service{Store: &MemoryStore{}}
	save := func(match map[string]string, sites ...string) AccountSummary {
		t.Helper()
		got, err := s.SaveIf(t.Context(), Account{
			Alias: "a", Origins: sites, Password: "not secret here", Match: match, CreatedVia: CreatedViaCLI, // gitleaks:allow
		}, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := save(map[string]string{"https://github.com": MatchHost}, "https://github.com")
	again := save(nil, "https://github.com", "https://gitlab.com")
	if first.Choice("https://github.com") != MatchHost || again.Choice("https://github.com") != MatchHost ||
		again.Choice("https://gitlab.com") != MatchWebsite {
		t.Fatalf("choices = %v then %v", first.Match, again.Match)
	}
	renamed, err := s.SetAgents(t.Context(), again, AgentsConfirm)
	if err != nil || !slices.Equal(renamed.Origins, again.Origins) || renamed.Choice("https://github.com") != MatchHost {
		t.Fatalf("after another change = %v %v, %v", renamed.Origins, renamed.Match, err)
	}
}
