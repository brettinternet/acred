package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

	// A lock that cannot be opened leaves the file to grow.
	h.deps.Activity = &activity.Log{Path: filepath.Join(t.TempDir(), "activity.jsonl")}
	if err := os.Mkdir(h.deps.Activity.Path+".lock", 0o700); err != nil {
		t.Fatal(err)
	}
	if out, _ := h.run(t, ExitOK, "doctor"); !strings.Contains(out, "activity is not shortened") {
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

// A sign-in over several pages is one entry, which says how it ended, and one
// that was submitted is no refusal for the popup to report.
func TestActivityOfAFollowedSignIn(t *testing.T) {
	h := newHarness(t)
	log := &activity.Log{Path: filepath.Join(t.TempDir(), "activity.jsonl")}
	h.deps.Activity = log
	h.add(t, "site", "https://example.com", testSeed)
	h.browser.pages = []fill.Page{{ID: "P1", URL: "https://example.com/login"}}
	s := serveMCP(t, h.deps)
	for _, later := range [][]laterPage{
		{{"https://example.com", []string{"totp"}}},
		{{"https://example.com", []string{"password"}}},
	} {
		h.browser.first, h.browser.later, h.browser.submits = []string{"username", "password"}, later, 0
		s.call(t, false, "fill", map[string]any{"alias": "site"})
	}
	// One cancelled after the password was sent, with a code still to give.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fills := 0
	h.browser.first, h.browser.later, h.browser.submits = []string{"username"}, []laterPage{{"https://example.com", []string{"password"}}}, 0
	h.browser.filling = func() {
		if fills++; fills == 2 {
			cancel()
		}
	}
	connect := func(context.Context) (Browser, error) { return h.browser, nil }
	_, err := recorded{operations{h.deps, mcpGrant(savePolicy{})}}.fill(ctx, connect, fill.Options{Alias: "site", TargetID: "P1"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled fill = %v", err)
	}
	entries, err := log.Entries()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		if e.Operation != "fill" {
			continue
		}
		got = append(got, fmt.Sprintf("%s %s %s %v", e.Origin, strings.Join(e.Fields, ","), e.Result, e.Submitted))
		if e.AgentRefused() {
			t.Errorf("%s is a refusal", e.Result)
		}
	}
	want := []string{
		"https://example.com username,password cancelled true",
		"https://example.com username,password asked_again true",
		"https://example.com username,password,totp ok false",
	}
	if !slices.Equal(got, want) {
		t.Errorf("activity = %q, want %q", got, want)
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

// countedStore notes every read, each of which may show a keyring prompt.
type countedStore struct {
	*vault.MemoryStore
	reads *[]string
}

func (s countedStore) List(ctx context.Context) ([]vault.Record, error) {
	*s.reads = append(*s.reads, "List")
	return s.MemoryStore.List(ctx)
}

func (s countedStore) Metadata(ctx context.Context, name string) ([]byte, error) {
	*s.reads = append(*s.reads, "Metadata "+name)
	return s.MemoryStore.Metadata(ctx, name)
}

func (s countedStore) Get(ctx context.Context, name string) ([]byte, []byte, error) {
	*s.reads = append(*s.reads, "Get "+name)
	return s.MemoryStore.Get(ctx, name)
}

// A record that read the store on its own would show a locked keyring's prompt
// at an agent's will.
func TestActivityReadsNoStoreOfItsOwn(t *testing.T) {
	calls := func(record bool) []string {
		h := newHarness(t)
		if record {
			h.deps.Activity = &activity.Log{Path: filepath.Join(t.TempDir(), "activity.jsonl")}
		}
		h.add(t, "prod", "https://example.com", "")
		var reads []string
		h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return countedStore{h.store, &reads}, nil }
		s := serveMCP(t, h.deps, "--account", "dev-*", "--allow-save", "https://example.com")
		for _, name := range []string{"prod", "unknown", "dev-unknown"} {
			s.fail(t, "fill", map[string]any{"alias": name})
		}
		s.fail(t, "save_account", map[string]any{"alias": "prod", "origins": []string{"https://example.com"}})
		return reads
	}
	without, with := calls(false), calls(true)
	if !slices.Equal(without, with) {
		t.Errorf("store calls = %v without the record, %v with it", without, with)
	}
}

// The entry of a change names the site it added, and a restore that ends before
// the choice has one.
func TestActivityOfAnAddedSiteAndARefusedRestore(t *testing.T) {
	h, _ := backupHarness(t)
	h.deps.Activity = &activity.Log{Path: filepath.Join(t.TempDir(), "activity.jsonl")}
	last := func() activity.Entry {
		t.Helper()
		entries, err := h.deps.Activity.Entries()
		if err != nil || len(entries) == 0 {
			t.Fatalf("entries = %v, %v", entries, err)
		}
		return entries[0]
	}
	h.add(t, "github", "https://example.com", "")
	path := h.backUp(t)
	h.prompt.answers = []string{"y", "ann", testPassword, ""}
	h.run(t, ExitOK, "account", "add", "github", "--site", "https://example.com", "--site", "https://added.example")
	if e := last(); e.Origin != "https://added.example" {
		t.Errorf("save = %+v", e)
	}
	h.prompt.answers = []string{"not the passphrase at all"}
	h.run(t, ExitError, "restore", path)
	if e := last(); e.Operation != "restore" || e.Result == activity.OK || e.Accounts != 0 {
		t.Errorf("restore = %+v", e)
	}
	// An export is one entry, and one that was declined is none.
	h.export(t, ExitOK, filepath.Join(t.TempDir(), "accounts.json"), "y")
	if e := last(); e.Operation != "export" || e.Result != activity.OK || e.Accounts != 1 || e.Alias != "" {
		t.Errorf("export = %+v", e)
	}
	before := last()
	h.export(t, ExitError, filepath.Join(t.TempDir(), "declined.json"), "n")
	if e := last(); !e.Time.Equal(before.Time) {
		t.Errorf("a declined export = %+v", e)
	}
	h.prompt.answers = []string{"y"}
	h.run(t, ExitOK, "import", exportFile(t, "name,url,username,password\nsite,https://new.example,ann,Second-pass\n"))
	if e := last(); e.Operation != "import" || e.Result != activity.OK || e.Accounts != 1 || e.Alias != "" {
		t.Errorf("import = %+v", e)
	}
}
