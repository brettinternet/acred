package vault

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/totp"
)

const (
	testPassword = "hunter2-correct-horse" // gitleaks:allow (test fixture)
	testSeed     = "JBSWY3DPEHPK3PXP"
)

// secretReadCounter fails the test if anything reads a secret it should not.
type secretReadCounter struct {
	*MemoryStore
	mu   sync.Mutex
	gets int
}

func (c *secretReadCounter) Get(ctx context.Context, alias string) ([]byte, []byte, error) {
	c.mu.Lock()
	c.gets++
	c.mu.Unlock()
	return c.MemoryStore.Get(ctx, alias)
}

func newService(t *testing.T) (*Service, *secretReadCounter) {
	t.Helper()
	store := &secretReadCounter{MemoryStore: &MemoryStore{}}
	clock := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	var mu sync.Mutex
	return &Service{Store: store, Now: func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(time.Nanosecond)
		return clock
	}}, store
}

func testAccount(t *testing.T) Account {
	t.Helper()
	c, err := totp.Parse("otpauth://totp/x?secret=" + testSeed + "&algorithm=SHA256&digits=8&period=60")
	if err != nil {
		t.Fatal(err)
	}
	return Account{
		Alias:      "github",
		Origins:    []string{"HTTPS://GitHub.com:443/", "https://github.com", "http://*.app.localhost:*"},
		Username:   "octocat",
		Password:   testPassword,
		TOTP:       &c,
		CreatedVia: CreatedViaCLI,
	}
}

func TestSaveRevealRoundTrip(t *testing.T) {
	ctx := context.Background()
	svc, store := newService(t)
	in := testAccount(t)
	if err := svc.Save(ctx, in, false); err != nil {
		t.Fatal(err)
	}

	sum, err := svc.Lookup(ctx, "github")
	if err != nil {
		t.Fatal(err)
	}
	wantOrigins := []string{"https://github.com", "http://*.app.localhost:*"}
	if fmt.Sprint(sum.Origins) != fmt.Sprint(wantOrigins) || !slices.Equal(sum.Fields, FieldNames()) || sum.TOTPDigits != 8 || sum.TOTPPeriod != time.Minute || sum.CreatedVia != CreatedViaCLI || sum.SavedAt.IsZero() {
		t.Fatalf("summary = %+v", sum)
	}

	// Metadata alone is readable and holds no secret. The username is in it, and
	// only there.
	meta, sec, err := store.MemoryStore.Get(ctx, "github")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{testPassword, "seed"} {
		if strings.Contains(string(meta), s) {
			t.Errorf("metadata contains %q: %s", s, meta)
		}
	}
	if sum.Username != "octocat" || strings.Contains(string(sec), "octocat") {
		t.Errorf("summary username = %q; secret holds it too: %t", sum.Username, strings.Contains(string(sec), "octocat"))
	}

	got, err := svc.Reveal(ctx, sum)
	if err != nil {
		t.Fatal(err)
	}
	if got.Username != "octocat" || got.Password != testPassword || !got.SavedAt.Equal(sum.SavedAt) {
		t.Fatalf("revealed %v", got)
	}
	at := time.Unix(1_700_000_000, 0)
	if got.TOTP == nil || got.TOTP.Algorithm() != totp.SHA256 || got.TOTP.Code(at) != in.TOTP.Code(at) {
		t.Fatalf("TOTP did not round-trip: %v", got.TOTP)
	}
}

func TestLookupAndListNeverReadSecrets(t *testing.T) {
	ctx := context.Background()
	svc, store := newService(t)
	if err := svc.Save(ctx, testAccount(t), false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Lookup(ctx, "github"); err != nil {
		t.Fatal(err)
	}
	if _, err := listed(ctx, svc, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := listed(ctx, svc, "https://github.com/login"); err != nil {
		t.Fatal(err)
	}
	if store.gets != 0 {
		t.Fatalf("Lookup/List read the secret %d times", store.gets)
	}
}

func TestRevealFailsAfterReplace(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	a := testAccount(t)
	if err := svc.Save(ctx, a, false); err != nil {
		t.Fatal(err)
	}
	sum, err := svc.Lookup(ctx, "github")
	if err != nil {
		t.Fatal(err)
	}
	a.Origins = []string{"https://evil.example"}
	a.Password = "replaced" // gitleaks:allow (test fixture)
	if err := svc.Save(ctx, a, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reveal(ctx, sum); err == nil || acrederr.CodeOf(err) != "" {
		t.Fatalf("Reveal after replace: err = %v, want plain error", err)
	}

	// The replacement is whole: old origins and TOTP are gone.
	a.TOTP = nil
	if err := svc.Save(ctx, a, false); err != nil {
		t.Fatal(err)
	}
	sum, err = svc.Lookup(ctx, "github")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(sum.Origins) != "[https://evil.example]" || slices.Contains(sum.Fields, FieldTOTP) {
		t.Fatalf("after replace: %+v", sum)
	}
	got, err := svc.Reveal(ctx, sum)
	if err != nil || got.TOTP != nil || got.Password != "replaced" {
		t.Fatalf("Reveal = %v, %v", got, err)
	}
}

func TestUnknownAccount(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	_, lookupErr := svc.Lookup(ctx, "nope")
	_, revealErr := svc.Reveal(ctx, AccountSummary{Alias: "nope"})
	deleteErr := svc.Delete(ctx, "nope")
	for name, err := range map[string]error{"Lookup": lookupErr, "Reveal": revealErr, "Delete": deleteErr} {
		if !acrederr.IsCode(err, acrederr.UnknownAccount) {
			t.Errorf("%s: err = %v, want unknown_account", name, err)
		}
	}

	if err := svc.Save(ctx, testAccount(t), false); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, "github"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Lookup(ctx, "github"); !acrederr.IsCode(err, acrederr.UnknownAccount) {
		t.Fatalf("Lookup after Delete: %v", err)
	}
}

func testTOTP(t *testing.T, bytes int) *totp.Config {
	t.Helper()
	c, err := totp.New(make([]byte, bytes), totp.SHA1, totp.DefaultDigits, totp.DefaultPeriod)
	if err != nil {
		t.Fatal(err)
	}
	return &c
}

// An account stored over the limits of a save can still be edited.
func TestEditKeepsWhatIsOverTheLimits(t *testing.T) {
	old := testAccount(t)
	old.Password, old.TOTP = strings.Repeat("p", MaxSecretLength+1), testTOTP(t, MaxSecretLength)
	old.Origins = nil
	for i := range MaxSites + 1 {
		old.Origins = append(old.Origins, fmt.Sprintf("https://host%d.example", i))
	}
	edit := Edit{
		Account: Account{Alias: "renamed", Origins: old.Origins, CreatedVia: CreatedViaCLI},
		Keep:    []string{FieldPassword, FieldTOTP},
	}
	if _, err := edit.Apply(old); err != nil {
		t.Fatal(err)
	}
	edit.Account.Origins = append(slices.Clone(old.Origins), "https://one-more.example")
	if _, err := edit.Apply(old); err == nil {
		t.Fatal("a site was added to an account over the limit")
	}
}

func TestSaveValidation(t *testing.T) {
	ctx := context.Background()
	tests := map[string]func(*Account){
		"empty alias":        func(a *Account) { a.Alias = "" },
		"alias space":        func(a *Account) { a.Alias = "my account" },
		"password tab":       func(a *Account) { a.Password = testPassword + "\t" },
		"alias slash":        func(a *Account) { a.Alias = "a/b" },
		"alias backslash":    func(a *Account) { a.Alias = `a\b` },
		"alias control":      func(a *Account) { a.Alias = "a\x00b" },
		"alias dotdot":       func(a *Account) { a.Alias = ".." },
		"alias zero width":   func(a *Account) { a.Alias = "git\u200bhub" },
		"alias bidi":         func(a *Account) { a.Alias = "git\u202ehub" },
		"no origins":         func(a *Account) { a.Origins = nil },
		"origin path":        func(a *Account) { a.Origins = []string{"https://github.com/login"} },
		"http not allowed":   func(a *Account) { a.Origins = []string{"http://dev.example"} },
		"no values":          func(a *Account) { a.Username, a.Password, a.TOTP = "", "", nil },
		"zero TOTP":          func(a *Account) { a.TOTP = &totp.Config{} },
		"unknown created_by": func(a *Account) { a.CreatedVia = "web" },
		"password too long":  func(a *Account) { a.Password = strings.Repeat("p", MaxSecretLength+1) },
		"TOTP too long":      func(a *Account) { a.TOTP = testTOTP(t, MaxSecretLength) },
		"too many sites": func(a *Account) {
			for i := range MaxSites + 1 {
				a.Origins = append(a.Origins, fmt.Sprintf("https://host%d.example", i))
			}
		},
		"site too long": func(a *Account) { a.Origins = []string{"https://" + strings.Repeat("a.", MaxSite/2) + "example"} },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			svc, _ := newService(t)
			a := testAccount(t)
			mutate(&a)
			err := svc.Save(ctx, a, false)
			if err == nil {
				t.Fatal("Save succeeded")
			}
			if strings.Contains(err.Error(), testPassword) || strings.Contains(err.Error(), testSeed) {
				t.Fatalf("error exposes a secret: %v", err)
			}
		})
	}
}

func TestAllowHTTPOriginSurvivesReload(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	a := testAccount(t)
	a.Origins = []string{"http://dev.example:8080"}
	if err := svc.Save(ctx, a, true); err != nil {
		t.Fatal(err)
	}
	list, err := listed(ctx, svc, "http://dev.example:8080/login")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Alias != "github" {
		t.Fatalf("List = %+v", list)
	}
	sum, err := svc.Lookup(ctx, "github")
	if err != nil || !sum.Matches("http://dev.example:8080") {
		t.Fatalf("Lookup = %+v, %v", sum, err)
	}
	if _, err := svc.Reveal(ctx, sum); err != nil {
		t.Fatal(err)
	}
}

func TestListFiltersAndSorts(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	for _, alias := range []string{"zeta", "alpha", "local"} {
		a := testAccount(t)
		a.Alias = alias
		if alias == "local" {
			a.Origins = []string{"http://localhost:*"}
		}
		if err := svc.Save(ctx, a, false); err != nil {
			t.Fatal(err)
		}
	}
	all, err := listed(ctx, svc, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := aliases(all); got != "alpha,local,zeta" {
		t.Fatalf("List = %s", got)
	}
	local, err := listed(ctx, svc, "http://localhost:5173/login")
	if err != nil {
		t.Fatal(err)
	}
	if got := aliases(local); got != "local" {
		t.Fatalf("List(localhost) = %s", got)
	}
	if _, err := listed(ctx, svc, "not a url"); err == nil {
		t.Fatal("List accepted an invalid URL")
	}
}

func aliases(s []AccountSummary) string {
	var out []string
	for _, a := range s {
		out = append(out, a.Alias)
	}
	return strings.Join(out, ",")
}

// The suffix list grows between releases: a stored wildcard on a new entry must
// stay listed and be filled nowhere.
func TestStoredPublicSuffixWildcard(t *testing.T) {
	ctx := context.Background()
	svc, store := newService(t)
	a := testAccount(t)
	a.Origins = []string{"https://*.preview.example.com"}
	if err := svc.Save(ctx, a, false); err != nil {
		t.Fatal(err)
	}
	meta, sec, err := store.MemoryStore.Get(ctx, a.Alias)
	if err != nil {
		t.Fatal(err)
	}
	meta = []byte(strings.Replace(string(meta), "preview.example.com", "github.io", 1))
	if err := store.Put(ctx, a.Alias, meta, sec); err != nil {
		t.Fatal(err)
	}

	list, err := listed(ctx, svc, "")
	if err != nil || len(list) != 1 || fmt.Sprint(list[0].Origins) != "[https://*.github.io]" {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if matched, err := listed(ctx, svc, "https://evil.github.io"); err != nil || len(matched) != 0 || list[0].Matches("https://evil.github.io") {
		t.Fatalf("List(evil.github.io) = %+v, %v", matched, err)
	}
	a.Origins = list[0].Origins
	if err := svc.Save(ctx, a, false); err == nil {
		t.Fatal("Save accepted a public suffix wildcard")
	}
}

// An item written by a newer acred must be refused, not read in part.
func TestUnknownKeysFailToRead(t *testing.T) {
	ctx := context.Background()
	addKey := func(doc []byte) []byte {
		var m map[string]any
		if err := json.Unmarshal(doc, &m); err != nil {
			t.Fatal(err)
		}
		m["future_field"] = "x"
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, part := range []string{"metadata", "secret"} {
		t.Run(part, func(t *testing.T) {
			svc, store := newService(t)
			if err := svc.Save(ctx, testAccount(t), false); err != nil {
				t.Fatal(err)
			}
			meta, sec, err := store.MemoryStore.Get(ctx, "github")
			if err != nil {
				t.Fatal(err)
			}
			if part == "metadata" {
				meta = addKey(meta)
			} else {
				sec = addKey(sec)
			}
			if err := store.Put(ctx, "github", meta, sec); err != nil {
				t.Fatal(err)
			}
			sum, err := svc.Lookup(ctx, "github")
			if part == "metadata" {
				if err == nil {
					t.Fatal("Lookup read metadata with an unknown key")
				}
				if _, err := listed(ctx, svc, ""); err == nil {
					t.Fatal("List read metadata with an unknown key")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Reveal(ctx, sum); err == nil || !strings.Contains(err.Error(), "future_field") {
				t.Fatalf("Reveal err = %v, want unknown key error", err)
			}
		})
	}
}

func TestSecretsNeverPrinted(t *testing.T) {
	ctx := context.Background()
	svc, store := newService(t)
	a := testAccount(t)
	if err := svc.Save(ctx, a, false); err != nil {
		t.Fatal(err)
	}
	sum, err := svc.Lookup(ctx, "github")
	if err != nil {
		t.Fatal(err)
	}
	summaryJSON, err := json.Marshal(sum)
	if err != nil {
		t.Fatal(err)
	}
	printed := []string{
		fmt.Sprintf("%v %+v %#v %s %x", a, a, a, a, a),
		fmt.Sprintf("%v %+v %#v", sum, sum, sum),
		string(summaryJSON),
	}

	// A corrupt secret must not be echoed in the error.
	meta, _, err := store.MemoryStore.Get(ctx, "github")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "github", meta, []byte(`{"username":"octocat","password":"`+testPassword+`"!!`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reveal(ctx, sum); err == nil {
		t.Fatal("Reveal read a corrupt secret")
	} else {
		printed = append(printed, err.Error())
	}

	for _, p := range printed {
		if strings.Contains(p, testPassword) || strings.Contains(p, testSeed) {
			t.Errorf("printed a secret: %s", p)
		}
	}
}

// Only an account created at the terminal may hold commands, and like other
// secrets they are never printed.
func TestCommandAccounts(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	const command = "printf command-string-marker"
	a := Account{
		Alias: "cmd", Origins: []string{"https://example.com"}, CreatedVia: CreatedViaCLI,
		UsernameCommand: command, PasswordCommand: command, TOTPCommand: command,
	}
	for _, mcp := range []Account{
		{UsernameCommand: command, Password: testPassword},
		{Username: "ann", PasswordCommand: command},
		{Username: "ann", Password: testPassword, TOTPCommand: command},
	} {
		mcp.Alias, mcp.Origins, mcp.CreatedVia = a.Alias, a.Origins, CreatedViaMCP
		if err := svc.Save(ctx, mcp, false); err == nil || !strings.Contains(err.Error(), "terminal") {
			t.Fatalf("saved a command over MCP: %v", err)
		}
	}

	if err := svc.Save(ctx, a, false); err != nil {
		t.Fatal(err)
	}
	sum, err := svc.Lookup(ctx, "cmd")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sum.Fields, FieldNames()) || sum.TOTPDigits != 6 || sum.TOTPPeriod != 30*time.Second {
		t.Fatalf("summary = %+v", sum)
	}
	got, err := svc.Reveal(ctx, sum)
	if err != nil {
		t.Fatal(err)
	}
	if got.UsernameCommand != command || got.PasswordCommand != command || got.TOTPCommand != command || got.TOTP != nil {
		t.Fatal("commands did not survive the round trip")
	}
	if p := fmt.Sprintf("%v %+v %#v %s %x", got, got, got, got, got); strings.Contains(p, "command-string-marker") {
		t.Fatalf("printed a command: %s", p)
	}
}

func TestMemoryStoreConcurrent(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			a := testAccount(t)
			a.Alias = fmt.Sprintf("acct-%d", i%4)
			for range 50 {
				if err := svc.Save(ctx, a, false); err != nil {
					t.Error(err)
					return
				}
				if sum, err := svc.Lookup(ctx, a.Alias); err == nil {
					_, _ = svc.Reveal(ctx, sum)
				}
				if _, err := listed(ctx, svc, ""); err != nil {
					t.Error(err)
					return
				}
				_ = svc.Delete(ctx, a.Alias)
			}
		})
	}
	wg.Wait()
}

// An account entered at the terminal while another save is deciding whether to
// replace the alias must not be overwritten by it.
func TestSaveIfExcludesOtherSaves(t *testing.T) {
	s := &Service{Store: &MemoryStore{}}
	account := func(via string) Account {
		return Account{Alias: "site", Origins: []string{"https://example.com"}, Username: "ann", Password: "fake", CreatedVia: via}
	}
	if err := s.Save(t.Context(), account(CreatedViaMCP), false); err != nil {
		t.Fatal(err)
	}
	cli := make(chan error, 1)
	_, err := s.SaveIf(t.Context(), account(CreatedViaMCP), false, func(*AccountSummary) error {
		go func() { cli <- s.Save(t.Context(), account(CreatedViaCLI), false) }()
		select {
		case err := <-cli:
			t.Errorf("a save landed between the check and the write: %v", err)
			cli <- err
		case <-time.After(50 * time.Millisecond):
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-cli; err != nil {
		t.Fatal(err)
	}
	got, err := s.Lookup(t.Context(), "site")
	if err != nil || got.CreatedVia != CreatedViaCLI {
		t.Fatalf("created_via = %q, %v", got.CreatedVia, err)
	}
}

// Rejecting a lookalike alias on save must not strand an account that has one.
func TestStoredFormatCharacterAliasCanBeRemoved(t *testing.T) {
	s := &Service{Store: &MemoryStore{}}
	a := testAccount(t)
	a.SavedAt = time.Unix(1, 0)
	meta, sec, err := a.encode()
	if err != nil {
		t.Fatal(err)
	}
	const alias = "git\u200bhub"
	if err := s.Store.Put(t.Context(), alias, meta, sec); err != nil {
		t.Fatal(err)
	}
	if list, err := listed(t.Context(), s, ""); err != nil || aliases(list) != alias {
		t.Fatalf("List = %q, %v", aliases(list), err)
	}
	if err := s.Delete(t.Context(), alias); err != nil {
		t.Fatal(err)
	}
}

// A save must not hang behind another holder of the lock.
func TestLockFileGivesUp(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	unlock, err := lockFile(t.Context(), "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockFile(t.Context(), "", 30*time.Millisecond); !acrederr.IsCode(err, acrederr.StoreUnavailable) {
		t.Fatalf("held lock: %v", err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := lockFile(cancelled, "", time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	unlock()
	again, err := lockFile(t.Context(), "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	again()
}

func TestPartialAccounts(t *testing.T) {
	ctx := context.Background()
	for _, fields := range [][]string{{FieldUsername}, {FieldPassword}, {FieldTOTP}, {FieldPassword, FieldTOTP}} {
		svc, _ := newService(t)
		a := testAccount(t)
		if !slices.Contains(fields, FieldUsername) {
			a.Username = ""
		}
		if !slices.Contains(fields, FieldPassword) {
			a.Password = ""
		}
		if !slices.Contains(fields, FieldTOTP) {
			a.TOTP = nil
		}
		if err := svc.Save(ctx, a, false); err != nil {
			t.Fatal(err)
		}
		sum, err := svc.Lookup(ctx, a.Alias)
		if err != nil || !slices.Equal(sum.Fields, fields) {
			t.Fatalf("Lookup = %+v, %v, want fields %v", sum, err, fields)
		}
		got, err := svc.Reveal(ctx, sum)
		if err != nil || got.Username != a.Username || got.Password != a.Password || (got.TOTP == nil) != (a.TOTP == nil) {
			t.Fatalf("Reveal = %v, %v", got, err)
		}
	}
}

// The setting for agents is what keeps an agent from an account: a value that is
// not understood must not read as allow, and nothing but SetAgents changes it.
func TestAgentsSetting(t *testing.T) {
	ctx := context.Background()
	svc, store := newService(t)
	meta := `{"origins":["https://example.com"],"fields":["password"],"created_via":"cli",` +
		`"saved_at":"2026-01-01T00:00:00Z","agents":"Deny "}`
	if err := store.Put(ctx, "odd", []byte(meta), []byte(`{"password":"`+testPassword+`"}`)); err != nil { // gitleaks:allow (test fixture)
		t.Fatal(err)
	}
	lookup := func(alias string) AccountSummary {
		t.Helper()
		sum, err := svc.Lookup(ctx, alias)
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	if got := lookup("odd").Agents; got != AgentsDeny {
		t.Fatalf("unknown value reads as %q", got)
	}

	a := testAccount(t)
	if err := svc.Save(ctx, a, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetAgents(ctx, lookup(a.Alias), AgentsDeny); err != nil {
		t.Fatal(err)
	}
	// Saved again with no setting, as by a client that has none.
	if err := svc.Save(ctx, a, false); err != nil {
		t.Fatal(err)
	}
	sum := lookup(a.Alias)
	got, err := svc.Reveal(ctx, sum)
	if err != nil || sum.Agents != AgentsDeny || got.Password != a.Password || got.TOTP == nil {
		t.Fatalf("after saving again: %q, %v, %v", sum.Agents, got, err)
	}
}

// Metadata of an earlier build names no fields. The account is refused, and can
// still be listed, replaced, and removed.
func TestAccountOfEarlierBuild(t *testing.T) {
	ctx := context.Background()
	svc, store := newService(t)
	meta := `{"origins":["https://example.com"],"created_via":"cli","saved_at":"2026-01-01T00:00:00Z"}`
	if err := store.Put(ctx, "old", []byte(meta), []byte(`{"username":"ann","password":"`+testPassword+`"}`)); err != nil { // gitleaks:allow (test fixture)
		t.Fatal(err)
	}
	list, err := listed(ctx, svc, "https://example.com/")
	if err != nil || aliases(list) != "old" || len(list[0].Fields) != 0 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	sum, err := svc.Lookup(ctx, "old")
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{sum.CheckFillable(), func() error { _, err := svc.Reveal(ctx, sum); return err }()} {
		if err == nil || !strings.Contains(err.Error(), "add it again") {
			t.Fatalf("err = %v, want a request to add it again", err)
		}
	}
	a := testAccount(t)
	a.Alias = "old"
	if err := svc.Save(ctx, a, false); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, "old"); err != nil {
		t.Fatal(err)
	}
}

func TestGeneratePassword(t *testing.T) {
	seen := map[string]bool{}
	for range 500 {
		p, err := GeneratePassword(GeneratedLength)
		if err != nil {
			t.Fatal(err)
		}
		alphabet := strings.Join(passwordClasses, "")
		if len(p) != 24 || strings.Trim(p, alphabet) != "" || seen[p] {
			t.Fatalf("password of %d characters outside the alphabet, or repeated", len(p))
		}
		for _, class := range passwordClasses {
			if !strings.ContainsAny(p, class) {
				t.Fatalf("no character of %q", class)
			}
		}
		seen[p] = true
	}
}

func TestNamedFields(t *testing.T) {
	service, reads := newService(t)
	a := Account{
		Alias: "aws", Origins: []string{"https://example.com"}, CreatedVia: CreatedViaCLI,
		Values:       map[string]string{"account": "123456789012"},
		SecretValues: map[string]string{"pin": "4321-secret"},
	}
	saved, err := service.SaveIf(t.Context(), a, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := listed(t.Context(), service, "")
	if err != nil {
		t.Fatal(err)
	}
	if reads.gets != 0 || !slices.Equal(listed[0].Fields, []string{"account", "pin"}) ||
		listed[0].Values["account"] != "123456789012" || !slices.Equal(listed[0].SecretFields, []string{"pin"}) {
		t.Fatalf("listed = %+v after %d secret reads", listed[0], reads.gets)
	}
	revealed, err := service.Reveal(t.Context(), saved)
	if err != nil || revealed.SecretValues["pin"] != "4321-secret" {
		t.Fatalf("revealed %d secret fields, %v", len(revealed.SecretValues), err)
	}
	meta, err := reads.Metadata(t.Context(), "aws")
	if err != nil {
		t.Fatal(err)
	}
	for _, shown := range []string{string(meta), fmt.Sprintf("%v %+v %#v %v", revealed, revealed, revealed, listed)} {
		if strings.Contains(shown, "4321-secret") {
			t.Fatalf("a secret field shows: %s", shown)
		}
	}

	for name, values := range map[string]map[string]string{
		"reserved":  {"New-Password": "v"},
		"comma":     {"a,b": "v"},
		"equals":    {"pin=4321-secret": "v"},
		"invisible": {"pin\u200b": "v"},
		"newline":   {"a": "v\nw"},
		"long":      {"a": strings.Repeat("v", 513)},
		"clash":     {"PIN": "v"},
	} {
		bad := a
		bad.Values = values
		if err := service.Save(t.Context(), bad, false); err == nil || strings.Contains(err.Error(), "4321") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNamedFieldsOfSecretAndMetadataMustAgree(t *testing.T) {
	service, store := newService(t)
	saved, err := service.SaveIf(t.Context(), Account{
		Alias: "a", Origins: []string{"https://example.com"}, CreatedVia: CreatedViaCLI,
		Values: map[string]string{"account": "1"}, SecretValues: map[string]string{"pin": "4321-secret"},
	}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	meta, sec, err := store.MemoryStore.Get(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	for name, changed := range map[string]string{
		"missing":   "",
		"renamed":   `"other":"4321-secret"`,
		"extra":     `"pin":"4321-secret","other":"x"`,
		"not named": `"pin":"4321-secret","account":"2"`,
	} {
		bad := strings.Replace(string(sec), `"pin":"4321-secret"`, changed, 1)
		if err := store.Put(t.Context(), "a", meta, []byte(bad)); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Reveal(t.Context(), saved); err == nil || !strings.Contains(err.Error(), "disagree") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The command in a remedy has to name the account that it is about.
func TestShellQuoteOfHiddenCharactersNamesTheSame(t *testing.T) {
	const name = "a'\\b\u202ec\u200bd\U000e0001é"
	quoted := ShellQuote(name)
	if HidesCharacters(quoted) {
		t.Fatalf("ShellQuote = %q, which hides characters", quoted)
	}
	got, err := exec.CommandContext(t.Context(), "bash", "-c", "printf %s "+quoted).Output()
	if err != nil || string(got) != name {
		t.Fatalf("bash reads %q as %q, %v", quoted, got, err)
	}
}

// listed is the accounts of a listing that must read every one.
func listed(ctx context.Context, s *Service, pageURL string) ([]AccountSummary, error) {
	listing, err := s.List(ctx, pageURL)
	if err != nil {
		return nil, err
	}
	return listing.Whole()
}

// An account keeps its last five replaced passwords, whatever saves it.
func TestPreviousPasswords(t *testing.T) {
	ctx := t.Context()
	svc, _ := newService(t)
	save := func(password, command string, sites ...string) {
		t.Helper()
		err := svc.Save(ctx, Account{
			Alias: "a", Origins: sites, Username: "ann", Password: password, PasswordCommand: command, CreatedVia: CreatedViaCLI,
		}, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func() (Account, string) {
		t.Helper()
		summary, err := svc.Lookup(ctx, "a")
		if err != nil {
			t.Fatal(err)
		}
		account, err := svc.Reveal(ctx, summary)
		if err != nil {
			t.Fatal(err)
		}
		var previous []string
		for _, p := range account.Previous {
			previous = append(previous, p.Password)
		}
		return account, strings.Join(previous, " ")
	}
	const one, two = "https://one.example", "https://two.example"
	save("p0", "", one)
	save("p1", "", one, two)
	for i := 2; i <= 6; i++ {
		save(fmt.Sprintf("p%d", i), "", one, two)
	}
	account, previous := read()
	if previous != "p5 p4 p3 p2 p1" || !slices.Equal(account.Previous[4].Origins, []string{one, two}) ||
		!account.Previous[0].Replaced.Equal(account.SavedAt) {
		t.Fatalf("previous = %s, %v", previous, account.Previous[4].Origins)
	}
	save("p6", "", one)
	if _, again := read(); again != previous {
		t.Fatalf("the same password again: %s", again)
	}
	// One that a command replaces is kept, and what a command prints is not.
	save("", "echo made-up", one)
	save("p7", "", one)
	if _, got := read(); got != "p6 p5 p4 p3 p2" {
		t.Fatalf("after a command: %s", got)
	}
	// An edit keeps it too, and one that is used again is not also a previous one.
	account, _ = read()
	summary, err := svc.Lookup(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Edit(ctx, summary, Edit{
		Account: Account{Alias: "a", Origins: []string{one}, CreatedVia: CreatedViaCLI},
		Keep:    []string{"username"}, Restore: account.Previous[1].Replaced,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if account, got := read(); account.Password != "p5" || got != "p7 p6 p4 p3 p2" {
		t.Fatalf("restored %s, previous %s", account.Password, got)
	}
	// The time names an entry, also where the clock stands still or is set back.
	stopped := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, now := range []time.Time{stopped, stopped, stopped, stopped.Add(time.Nanosecond), stopped} {
		svc.Now = func() time.Time { return now }
		save(fmt.Sprintf("q%d", i), "", one)
	}
	account, _ = read()
	named := map[int64]bool{}
	for _, p := range account.Previous {
		named[p.Replaced.UnixNano()] = true
	}
	if len(named) != len(account.Previous) {
		t.Fatalf("times = %d of %d differ", len(named), len(account.Previous))
	}
	// Nor is a password lost where the account cannot be read to keep it.
	meta, _, err := svc.Store.Get(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.Put(ctx, "a", meta, []byte(`{"unknown":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := svc.Save(ctx, Account{Alias: "a", Origins: []string{one}, Password: "p8", CreatedVia: CreatedViaCLI}, false); err == nil {
		t.Fatal("saved over an account that cannot be read")
	}
}
