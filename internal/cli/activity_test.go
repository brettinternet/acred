package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// A sign-in, refusals, and saves, with secrets, usernames, and addresses that
// must not reach the file.
func TestActivityHoldsNoValueAndSaysWhatHappened(t *testing.T) {
	h := newHarness(t)
	log := &activity.Log{Path: filepath.Join(t.TempDir(), "acred", "activity.jsonl")}
	h.deps.Activity = log
	const username = "ann-private@example.org"
	h.prompt.answers = []string{username, testPassword, testSeed}
	h.run(t, ExitOK, "account", "add", "github", "--site", "https://example.com")
	h.browser.pages = []fill.Page{{ID: "P1", URL: "https://example.com/reset/path-secret?token=query-secret"}}

	s := serveMCP(t, h.deps, "--allow-save", "https://allowed.example")
	s.call(t, false, "fill", map[string]any{"alias": "github"})
	// A username typed as a name, and an address with more than its site.
	s.fail(t, "fill", map[string]any{"alias": username})
	s.fail(t, "save_account", map[string]any{
		"alias": "other", "origins": []string{"https://example.com/oauth?code=query-secret"},
		"username": username, "password": testPassword,
	})
	s.fail(t, "save_account", map[string]any{
		"alias": "other", "origins": []string{"https://refused.example"}, "password": testPassword,
	})
	s.call(t, false, "save_account", map[string]any{
		"alias": "made", "origins": []string{"https://allowed.example"}, "username": username,
		"password": testPassword, "secret_fields": map[string]string{"pin": "pin-value-secret"},
	})

	data, err := os.ReadFile(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{username, testPassword, testSeed, "path-secret", "query-secret", "pin-value-secret", "/oauth"} {
		if strings.Contains(string(data), private) {
			t.Errorf("the file holds %q: %s", private, data)
		}
	}
	if info, err := os.Stat(log.Path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v", info.Mode(), err)
	}

	out, _ := h.run(t, ExitOK, "--json", "activity")
	var listed struct{ Activity []activity.Entry }
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range listed.Activity {
		got = append(got, strings.Join([]string{e.Client, e.ClientName, e.Operation, e.Alias, e.Origin, e.Result}, " "))
	}
	want := []string{
		"mcp test save made https://allowed.example ok",
		"mcp test save  https://refused.example not_permitted",
		"mcp test save  https://example.com usage",
		"mcp test fill   unknown_account",
		"mcp test fill github https://example.com ok",
		"cli  save github https://example.com ok",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("activity =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// An agent that named no account is not told of one removed during its fill, and
// the person's record is.
func TestActivityNamesWhatTheAgentIsNotTold(t *testing.T) {
	h := newHarness(t)
	log := &activity.Log{Path: filepath.Join(t.TempDir(), "activity.jsonl")}
	h.deps.Activity = log
	h.add(t, "github", "https://example.com", "")
	accounts := &vault.Service{Store: h.store}
	h.browser.filling = func() {
		if err := accounts.Delete(context.Background(), "github"); err != nil {
			t.Error(err)
		}
	}
	s := serveMCP(t, h.deps)
	if result := s.call(t, false, "fill", map[string]any{}); strings.Contains(result, "github") {
		t.Fatalf("the agent was told the name: %s", result)
	}
	entries, err := log.Entries()
	if err != nil || len(entries) == 0 || entries[0].Alias != "github" {
		t.Fatalf("entries = %+v, %v", entries, err)
	}
}

// A record that cannot be written, or that another process holds, costs the
// operation nothing, and doctor says when it cannot.
func TestActivityThatCannotBeRecorded(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.deps.Activity = &activity.Log{Path: filepath.Join(file, "activity.jsonl")}
	h.deps.ProbeBrowser = func(context.Context, Binding) (ProbedBrowser, error) { return fakeProbed{}, nil }
	h.add(t, "github", "https://example.com", "")
	out, errOut := h.run(t, ExitOK, "fill", "github")
	if !strings.Contains(out, "Filled") || errOut != "" {
		t.Fatalf("fill = %q, %q", out, errOut)
	}
	if out, _ := h.run(t, ExitOK, "doctor"); !strings.Contains(out, "activity is not recorded") {
		t.Fatalf("doctor = %q", out)
	}

	h.deps.Activity = &activity.Log{Path: filepath.Join(t.TempDir(), "activity.jsonl")}
	unlock, err := vault.LockFile(t.Context(), h.deps.Activity.Path+".lock", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	before := time.Now()
	h.run(t, ExitOK, "fill", "github")
	if took := time.Since(before); took > 3*time.Second {
		t.Fatalf("a held lock kept the fill waiting for %s", took)
	}
	if out, _ := h.run(t, ExitOK, "doctor"); strings.Contains(out, "activity is not recorded") {
		t.Fatalf("doctor = %q", out)
	}
}

// The popup says so only while the refusal still stands.
func TestRefusedOn(t *testing.T) {
	now := time.Now()
	const site = "https://example.com"
	entry := func(ago time.Duration, client, result string) activity.Entry {
		return activity.Entry{Time: now.Add(-ago), Client: client, Operation: "fill", Origin: site, Result: result}
	}
	for name, tc := range map[string]struct {
		newestFirst []activity.Entry
		want        bool
	}{
		"an agent's":             {[]activity.Entry{entry(time.Minute, "mcp", "no_matching_account")}, true},
		"the person's own":       {[]activity.Entry{entry(time.Minute, "tui", "no_field")}, false},
		"too old":                {[]activity.Entry{entry(11*time.Minute, "mcp", "no_field")}, false},
		"followed by a sign-in":  {[]activity.Entry{entry(time.Second, "extension", "ok"), entry(time.Minute, "mcp", "no_field")}, false},
		"after a sign-in":        {[]activity.Entry{entry(time.Second, "cli", "no_field"), entry(time.Minute, "mcp", "ok")}, true},
		"on another site alone":  {[]activity.Entry{{Time: now, Client: "mcp", Operation: "fill", Origin: "https://b.example", Result: "no_field"}}, false},
		"of a cancelled request": {[]activity.Entry{entry(time.Minute, "mcp", "cancelled")}, false},
	} {
		if _, got := refusedOn(tc.newestFirst, site, now); got != tc.want {
			t.Errorf("%s: refused = %v", name, got)
		}
	}
}

// A save that the store says is in use is a save, and one that may yet take is
// still of an account of that name: the record does not say less.
func TestActivityOfASaveThatFailedAfterWriting(t *testing.T) {
	h := newHarness(t)
	h.deps.Activity = &activity.Log{Path: filepath.Join(t.TempDir(), "activity.jsonl")}
	store := &halfStore{MemoryStore: h.store, put: true}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return store, nil }
	for _, c := range []struct {
		cause        error
		name, result string
	}{
		{vault.ErrSaved, "github", activity.OK},
		{vault.ErrUnsettled, "github", "store_unavailable"},
		{nil, "", "store_unavailable"},
	} {
		store.cause = c.cause
		h.prompt.answers = []string{"ann", testPassword, ""}
		h.run(t, ExitError, "account", "add", "github", "--site", "https://example.com")
		entries, err := h.deps.Activity.Entries()
		if err != nil || len(entries) == 0 || entries[0].Alias != c.name || entries[0].Result != c.result {
			t.Fatalf("%v: entries = %+v, %v", c.cause, entries, err)
		}
	}
}
