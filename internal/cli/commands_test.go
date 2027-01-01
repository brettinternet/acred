package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	testPassword = "hunter2-secret"   // gitleaks:allow (test fixture)
	testSeed     = "JBSWY3DPEHPK3PXP" // gitleaks:allow (test fixture)
)

// fakePrompter answers prompts in order.
type fakePrompter struct {
	noTerminal bool
	answers    []string
	asked      []string // "line" or "secret" per prompt
	prompts    []string
	said       []string
	// replaceSame answers whether to replace the account of the same website that
	// has the typed username, which takes no answer of answers.
	replaceSame string
}

func (p *fakePrompter) Terminal() bool { return !p.noTerminal }
func (p *fakePrompter) Close() error   { return nil }

func (p *fakePrompter) Say(message string) { p.said = append(p.said, message) }

func (p *fakePrompter) Line(_ context.Context, prompt string) (string, error) {
	p.prompts = append(p.prompts, prompt)
	if strings.Contains(prompt, "has this username") {
		return p.replaceSame, nil
	}
	return p.next("line")
}

func (p *fakePrompter) Secret(_ context.Context, prompt string) (string, error) {
	p.prompts = append(p.prompts, prompt)
	return p.next("secret")
}

func (p *fakePrompter) next(kind string) (string, error) {
	p.asked = append(p.asked, kind)
	if len(p.answers) == 0 {
		return "", io.EOF
	}
	a := p.answers[0]
	p.answers = p.answers[1:]
	return a, nil
}

// fakeBrowser is a browser whose page script always succeeds.
type fakeBrowser struct {
	pages  []fill.Page
	opened string
	sent   []string // the arguments of each page script call, as JSON
	// origin is what the page says it is; empty is https://example.com.
	origin string
	// filling runs while a fill is on its way to the page.
	filling func()
	// later are the pages that come after each submit, in turn.
	first   []string // the fields of the first page, if not the username and password
	later   []laterPage
	submits int
}

type laterPage struct {
	origin string
	filled []string
}

func (b *fakeBrowser) Pages(context.Context) ([]fill.Page, error) { return b.pages, nil }
func (b *fakeBrowser) Close() error                               { return nil }
func (b *fakeBrowser) ScriptDigest() string                       { return fill.ScriptDigest() }

func (b *fakeBrowser) Open(_ context.Context, id string) (fill.Realm, error) {
	b.opened = id
	return b, nil
}

func (b *fakeBrowser) Call(_ context.Context, op string, arg any) (json.RawMessage, error) {
	raw, err := json.Marshal([]any{op, arg})
	if err != nil {
		return nil, err
	}
	b.sent = append(b.sent, string(raw))
	if op == "fill" && b.filling != nil {
		b.filling()
	}
	var parsed struct {
		Only []string
		Next bool
	}
	data, _ := json.Marshal(arg)
	_ = json.Unmarshal(data, &parsed)
	// What comes after a sign-in here is a form for a new password, which ends it
	// at once.
	if op == "submit" {
		b.submits++
	}
	if b.submits > 0 && b.submits <= len(b.later) {
		page := b.later[b.submits-1]
		return json.Marshal(map[string]any{"origin": page.origin, "filled": page.filled, "left": true})
	}
	if op == "detect" && parsed.Next {
		return json.Marshal(map[string]any{"code": "no_field", "message": "a new password", "newPassword": true})
	}
	filled := parsed.Only
	if filled == nil {
		filled = []string{"username", "password"}
		if b.first != nil {
			filled = b.first
		}
	}
	return json.Marshal(map[string]any{"origin": cmp.Or(b.origin, "https://example.com"), "filled": filled, "left": true})
}

type harness struct {
	store   *vault.MemoryStore
	prompt  *fakePrompter
	browser *fakeBrowser
	bound   []Binding // the binding of each browser opened
	deps    Dependencies
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	// A developer's own binding must not reach the tests.
	t.Setenv("ACRED_CDP_ENDPOINT", "")
	t.Setenv("ACRED_USER_DATA_DIR", "")
	for _, name := range []string{"ACRED_STORE", "ACRED_STORE_PATH", "ACRED_STORE_KEY_FILE"} {
		t.Setenv(name, "")
	}
	t.Setenv("ACRED_EXTENSION", "")
	// A test run over SSH still asks its own confirmer.
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	// Never the user's own configuration file.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("ACRED_CONFIG", "")
	h := &harness{
		store:   &vault.MemoryStore{},
		prompt:  &fakePrompter{},
		browser: &fakeBrowser{pages: []fill.Page{{ID: "P1", URL: "https://example.com/login"}}},
	}
	h.deps = Dependencies{
		OpenStore: func(vault.Options) (vault.Store, error) { return h.store, nil },
		OpenBrowser: func(_ context.Context, binding Binding) (Browser, error) {
			h.bound = append(h.bound, binding)
			return h.browser, nil
		},
		// The start of a step, so a TOTP fill does not wait.
		Queue:    &totp.Queue{CacheDir: t.TempDir(), Now: func() time.Time { return time.Unix(3_000_000, 0) }},
		Prompter: h.prompt,
	}
	return h
}

// run executes acred, checks the exit code, and checks that no output holds a secret.
func (h *harness) run(t *testing.T, wantCode int, args ...string) (string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := RunWithDeps(t.Context(), append([]string{"acred"}, args...), BuildInfo{}, h.deps, &out, &errOut)
	if code != wantCode {
		t.Fatalf("%v: exit=%d, want %d; stdout=%q stderr=%q", args, code, wantCode, out.String(), errOut.String())
	}
	for _, secret := range []string{testPassword, testSeed} {
		if strings.Contains(out.String()+errOut.String(), secret) {
			t.Fatalf("%v: output holds a secret: stdout=%q stderr=%q", args, out.String(), errOut.String())
		}
	}
	return out.String(), errOut.String()
}

func (h *harness) add(t *testing.T, alias, originURL, seed string) {
	t.Helper()
	h.prompt.answers = []string{"ann", testPassword, seed}
	h.run(t, ExitOK, "account", "add", alias, "--site", originURL)
}

func (h *harness) password(t *testing.T, alias string) string {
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
	return account.Password
}

func TestAccountCommands(t *testing.T) {
	h := newHarness(t)
	h.prompt.answers = []string{"ann", testPassword, testSeed}
	out, _ := h.run(t, ExitOK, "--json", "account", "add", "site",
		"--site", "https://Example.com:443", "--site", "http://localhost:*")
	if want := `{"alias":"site","origins":["https://example.com","http://localhost:*"],"fields":["username","password","totp"],"created_via":"cli"}` + "\n"; out != want {
		t.Fatalf("add = %q, want %q", out, want)
	}
	// The username echoes; the password and TOTP seed must not.
	if got := strings.Join(h.prompt.asked, " "); got != "line secret secret" {
		t.Fatalf("prompts = %q", got)
	}
	h.add(t, "other", "https://other.example", "")

	out, _ = h.run(t, ExitOK, "account", "list", "--json", "--url", "https://example.com/login?next=/")
	if want := `{"accounts":[{"alias":"site","origins":["https://example.com","http://localhost:*"],"fields":["username","password","totp"],"created_via":"cli"}]}` + "\n"; out != want {
		t.Fatalf("list --url = %q, want %q", out, want)
	}
	out, _ = h.run(t, ExitOK, "account", "list")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || strings.Join(strings.Fields(lines[1]), " ") != "other https://other.example username,password allow cli" ||
		!strings.HasPrefix(lines[2], "site ") {
		t.Fatalf("list = %q", out)
	}

	// Declining a replacement asks for no secret and changes nothing.
	h.prompt.answers, h.prompt.asked = []string{""}, nil
	h.run(t, ExitError, "account", "add", "site", "--site", "https://evil.example")
	if got := strings.Join(h.prompt.asked, " "); got != "line" {
		t.Fatalf("prompts after declining = %q", got)
	}
	out, _ = h.run(t, ExitOK, "account", "list", "--url", "https://evil.example", "--json")
	if out != `{"accounts":[]}`+"\n" || h.password(t, "site") != testPassword {
		t.Fatalf("declined replacement changed the account: %q", out)
	}

	h.prompt.answers = []string{"y", "bob", "new-password", ""}
	out, _ = h.run(t, ExitOK, "--json", "account", "add", "site", "--site", "https://new.example")
	if want := `{"alias":"site","origins":["https://new.example"],"fields":["username","password"],"created_via":"cli"}` + "\n"; out != want {
		t.Fatalf("replace = %q, want %q", out, want)
	}
	if h.password(t, "site") != "new-password" {
		t.Fatal("password was not replaced")
	}

	out, _ = h.run(t, ExitOK, "--json", "account", "rm", "site", "--yes")
	if out != `{"removed":"site"}`+"\n" {
		t.Fatalf("rm = %q", out)
	}
	out, _ = h.run(t, ExitError, "--json", "account", "rm", "site")
	if !strings.Contains(out, `"code":"unknown_account"`) {
		t.Fatalf("second rm = %q", out)
	}
}

func TestCommandAccountCommands(t *testing.T) {
	h := newHarness(t)
	h.approveSaves()
	// Only the fields without a command are prompted for.
	h.prompt.answers = []string{"ann", testSeed}
	h.run(t, ExitOK, "account", "add", "mixed", "--site", "https://example.com", "--password-command", "echo pw")
	if got := strings.Join(h.prompt.asked, " "); got != "line secret" {
		t.Fatalf("prompts = %q", got)
	}

	h.prompt.asked = nil
	all := []string{
		"account", "add", "all", "--site", "https://example.com",
		"--username-command", "echo ann", "--password-command", "echo pw", "--totp-command", "echo 123456",
	}
	h.run(t, ExitOK, all...)
	if len(h.prompt.asked) != 0 {
		t.Fatalf("prompts = %q", h.prompt.asked)
	}
	out, _ := h.run(t, ExitOK, "--json", "account", "list")
	if !strings.Contains(out, `{"alias":"all","origins":["https://example.com"],"fields":["username","password","totp"],"created_via":"cli"}`) {
		t.Fatalf("list = %q", out)
	}

	// Commands are still registered only at a terminal.
	h.prompt.noTerminal = true
	h.run(t, ExitUsage, all...)
	h.prompt.noTerminal = false
	h.run(t, ExitUsage, "account", "add", "empty", "--site", "https://example.com", "--password-command", " ")
}

func TestAccountAddAsks(t *testing.T) {
	h := newHarness(t)
	// Everything left out, with a refused answer before each that can be wrong.
	h.prompt.answers = []string{
		testPassword, "localhost:3000/login?x=1", // site
		"a/" + testPassword, "", // alias: refused, then the suggestion
		"ann", testPassword, "not base32!", testSeed,
	}
	out, _ := h.run(t, ExitOK, "account", "add")
	if want := "Saved account \"localhost-3000\" for http://localhost:3000 with username, password, totp\n"; out != want {
		t.Fatalf("add = %q, want %q", out, want)
	}
	said := strings.Join(h.prompt.said, "\n")
	if len(h.prompt.said) != 3 || strings.Contains(said, testPassword) || strings.Contains(said, "not base32") {
		t.Fatalf("said = %q", said)
	}
	if h.password(t, "localhost-3000") != testPassword {
		t.Fatal("the password typed before the bad TOTP secret was lost")
	}

	h.prompt.answers, h.prompt.said = []string{"x.example", "tabbed", "", testPassword + "\t", testPassword, ""}, nil
	h.run(t, ExitOK, "account", "add")
	if said = strings.Join(h.prompt.said, "\n"); !strings.Contains(said, "control characters") ||
		strings.Contains(said, testPassword) || h.password(t, "tabbed") != testPassword {
		t.Fatalf("a password with a tab: said %q", said)
	}
	h.run(t, ExitOK, "account", "rm", "tabbed", "--yes")

	// A taken suggestion is not offered again, and a typed alias replaces it.
	h.prompt.answers, h.prompt.prompts = []string{"localhost:3000", "mine", "", "", "", "ann", "", ""}, nil
	h.run(t, ExitOK, "account", "add")
	if h.prompt.prompts[1] != "Name [localhost-3000-2]: " {
		t.Fatalf("prompts = %q", h.prompt.prompts)
	}
	out, _ = h.run(t, ExitOK, "--json", "account", "ls", "--url", "http://localhost:3000")
	if !strings.Contains(out, `{"alias":"mine","origins":["http://localhost:3000"],"fields":["username"]`) {
		t.Fatalf("list = %q", out)
	}

	// The suggestion for a long host, numbered past 999, is a name that add takes.
	// Any item takes its name.
	label := strings.Repeat("a", 63)
	taken := []string{label + "."}
	for n := 2; n <= 999; n++ {
		taken = append(taken, vault.NumberName(label+".", n))
	}
	for _, name := range taken {
		if err := h.store.Put(t.Context(), name, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	h.prompt.answers, h.prompt.prompts = []string{label + ".example", "", "ann", "", ""}, nil
	h.run(t, ExitOK, "account", "add")
	if want := "Name [" + label[:59] + "-1000]: "; h.prompt.prompts[1] != want {
		t.Fatalf("prompt = %q, want %q", h.prompt.prompts[1], want)
	}

	// Nothing can list the stand-ins.
	for _, name := range taken {
		if err := h.store.Delete(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}

	// Typing an existing alias at the prompt still asks before replacing it.
	// With no question, the answers left would complete the account.
	h.prompt.answers = []string{"evil.example", "mine", "n", testPassword, "", ""}
	h.run(t, ExitError, "account", "add")
	if len(h.prompt.answers) != 3 {
		t.Fatalf("declining left the answers %q", h.prompt.answers)
	}

	// Cancelling while being asked again saves nothing.
	for _, answers := range [][]string{{testPassword}, {"x.example", "a b"}, {"x.example", "", "", "", "bad!"}, {"x.example", "", "", "", ""}} {
		h.prompt.answers = answers
		h.run(t, ExitError, "account", "add")
	}
	if out, _ = h.run(t, ExitOK, "--json", "account", "list", "--url", "https://x.example"); out != `{"accounts":[]}`+"\n" {
		t.Fatalf("a cancelled add saved %q", out)
	}
}

// cancelledStore is asked for an account just as acred is told to stop.
type cancelledStore struct {
	vault.Store
	cancel context.CancelFunc
}

func (s cancelledStore) Metadata(ctx context.Context, _ string) ([]byte, error) {
	s.cancel()
	return nil, ctx.Err()
}

// A cancelled lookup must not count as an account that has the suggested alias,
// or the search for a free one never ends.
func TestAccountAddCancelledLookup(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithCancel(t.Context())
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return cancelledStore{h.store, cancel}, nil }
	h.prompt.answers = []string{"site.example"}
	done := make(chan int, 1)
	go func() {
		done <- RunWithDeps(ctx, []string{"acred", "account", "add"}, BuildInfo{}, h.deps, io.Discard, io.Discard)
	}()
	select {
	case code := <-done:
		if code == ExitOK {
			t.Fatal("a cancelled add succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("account add did not stop")
	}
}

func TestAccountRemove(t *testing.T) {
	h := newHarness(t)
	out, errOut := h.run(t, ExitOK, "account", "list")
	if out != "" || !strings.Contains(errOut, "acred account add") {
		t.Fatalf("empty list: stdout=%q stderr=%q", out, errOut)
	}
	if _, errOut = h.run(t, ExitOK, "account", "list", "--url", "https://example.com"); !strings.Contains(errOut, "match") {
		t.Fatalf("empty list --url: stderr=%q", errOut)
	}
	h.add(t, "site", "example.com", "")

	// An unknown alias is reported before any question, and is not repeated.
	h.prompt.asked = nil
	_, errOut = h.run(t, ExitError, "account", "rm", testPassword)
	if !strings.Contains(errOut, "(unknown_account)") || len(h.prompt.asked) != 0 {
		t.Fatalf("unknown: stderr=%q, asked %q", errOut, h.prompt.asked)
	}
	// Neither JSON output nor a script is asked.
	h.run(t, ExitUsage, "--json", "account", "rm", "site")
	h.prompt.noTerminal = true
	h.run(t, ExitUsage, "account", "rm", "site")
	h.prompt.noTerminal = false
	if len(h.prompt.asked) != 0 {
		t.Fatalf("asked %q", h.prompt.asked)
	}
	for _, answers := range [][]string{{""}, {"no"}, nil} {
		h.prompt.answers = answers
		h.run(t, ExitError, "account", "rm", "site")
	}
	if h.password(t, "site") != testPassword {
		t.Fatal("removed without a yes")
	}
	h.prompt.answers = []string{"y"}
	h.run(t, ExitOK, "account", "remove", "site")
	h.add(t, "site", "example.com", "")
	h.prompt.noTerminal = true
	h.run(t, ExitOK, "account", "rm", "site", "--yes")
}

// The terminal may lose a passkey, but only once the person was told of it.
func TestPasskeyIsNamedBeforeItIsLost(t *testing.T) {
	h := newHarness(t)
	h.add(t, "site", "example.com", "")
	accounts := &vault.Service{Store: h.store}
	summary, err := accounts.Lookup(t.Context(), "site")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = accounts.SetPasskey(t.Context(), summary, &vault.Passkey{
		RPID: "example.com", CredentialID: []byte{1}, Algorithm: -48, UserHandle: []byte{2}, PrivateKey: []byte{3},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"account", "add", "site", "--site", "example.com"}, {"account", "rm", "site"}} {
		h.prompt.prompts, h.prompt.answers = nil, []string{"n"}
		h.run(t, ExitError, args...)
		if len(h.prompt.prompts) != 1 || !strings.Contains(h.prompt.prompts[0], "passkey for example.com") {
			t.Fatalf("%v asked %q", args, h.prompt.prompts)
		}
	}
	h.prompt.answers = []string{"y", "ann", testPassword, ""}
	h.run(t, ExitOK, "account", "add", "site", "--site", "example.com")
	if summary, err = accounts.Lookup(t.Context(), "site"); err != nil || summary.Passkey != nil {
		t.Fatalf("summary = %+v, %v", summary, err)
	}
}

// putRecorder keeps the last secret written, and may then fail the write.
type putRecorder struct {
	*vault.MemoryStore
	secret []byte
	fail   bool
}

func (r *putRecorder) Put(ctx context.Context, alias string, metadata, secret []byte) error {
	r.secret = secret
	if r.fail {
		return errors.New("the store is full")
	}
	return r.MemoryStore.Put(ctx, alias, metadata, secret)
}

// generated returns the password of the last write.
func (r *putRecorder) generated(t *testing.T) string {
	t.Helper()
	var secret struct{ Password string }
	if err := json.Unmarshal(r.secret, &secret); err != nil || len(secret.Password) != 24 {
		t.Fatalf("no generated password was written (%v)", err)
	}
	return secret.Password
}

// A generated password is in the store and in no output, of success or failure.
func TestGeneratedPassword(t *testing.T) {
	h := newHarness(t)
	store := &putRecorder{MemoryStore: h.store}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return store, nil }
	add := []string{"account", "add", "site", "--site", "https://example.com", "--generate-password"}
	clean := func(outputs ...string) {
		t.Helper()
		if strings.Contains(strings.Join(outputs, ""), store.generated(t)) {
			t.Fatalf("output holds the generated password: %q", outputs)
		}
	}

	h.prompt.answers = []string{"ann", ""}
	out, errOut := h.run(t, ExitOK, add...)
	clean(out, errOut)
	if got := strings.Join(h.prompt.asked, " "); got != "line secret" { // no password prompt
		t.Fatalf("prompts = %q", got)
	}
	first := h.password(t, "site")
	if first != store.generated(t) {
		t.Fatal("the generated password was not stored")
	}
	out, errOut = h.run(t, ExitOK, "--json", "fill", "site", "--only", "new-password")
	clean(out, errOut)
	if !strings.Contains(out, `"filled":["new-password"]`) || !strings.Contains(strings.Join(h.browser.sent, ""), first) {
		t.Fatalf("fill = %q", out)
	}

	// Replacing still asks.
	h.prompt.answers = []string{""}
	h.run(t, ExitError, add...)
	if h.password(t, "site") != first {
		t.Fatal("a declined replacement changed the password")
	}

	store.fail = true
	for _, args := range [][]string{add, append([]string{"--json"}, add...)} {
		h.prompt.answers = []string{"y", "ann", ""}
		out, errOut = h.run(t, ExitError, args...)
		clean(out, errOut)
	}

	s := serveMCP(t, h.deps, "--allow-save", "*", "--allow-overwrite")
	args := map[string]any{"alias": "dev", "origins": []string{"https://example.com"}, "generate_password": true}
	clean(s.call(t, true, "save_account", args))
	store.fail = false
	got := s.call(t, false, "save_account", args)
	clean(got)
	if !strings.Contains(got, `"fields":["password"]`) || h.password(t, "dev") != store.generated(t) {
		t.Fatalf("save = %s", got)
	}
	clean(s.call(t, false, "fill", map[string]any{"alias": "dev", "only": []string{"new-password"}}))
	clean(s.call(t, false, "list_accounts", nil))

	args["password"] = testPassword
	if e := s.fail(t, "save_account", args); e.Code != "usage" {
		t.Fatalf("both = %+v", e)
	}
	// Both names of the one value are refused over MCP too, and a missing value
	// is reported under the name the caller gave.
	if e := s.fail(t, "fill", map[string]any{"alias": "dev", "only": []string{"new-password", "password"}}); e.Code != "usage" {
		t.Fatalf("both names = %+v", e)
	}
	s.call(t, false, "save_account", map[string]any{"alias": "name-only", "origins": []string{"https://example.com"}, "username": "ann"})
	e := s.fail(t, "fill", map[string]any{"alias": "name-only", "only": []string{"new-password"}})
	if e.Code != acrederr.NoValue || e.Details["field"] != "new-password" {
		t.Fatalf("no value = %+v", e)
	}
}

// An alias that urfave would take for its help command still reaches the action.
func TestAliasNamedHelp(t *testing.T) {
	h := newHarness(t)
	for _, alias := range []string{"h", "help"} {
		h.add(t, alias, "https://example.com", "")
		h.run(t, ExitOK, "account", "rm", alias, "--yes")
		out, _ := h.run(t, ExitError, "--json", "fill", alias)
		if !strings.Contains(out, `"code":"unknown_account"`) {
			t.Fatalf("fill %s = %q", alias, out)
		}
	}
}

func TestRefusedCommandLines(t *testing.T) {
	add := []string{"account", "add", "site", "--site", "https://example.com"}
	tests := map[string][]string{
		"password flag":     append(add, "--password="+testPassword),
		"password sources":  append(add, "--generate-password", "--password-command", "echo "+testPassword),
		"password twice":    {"fill", "site", "--only", "password,new-password"},
		"totp flag":         append(add, "--totp", testSeed),
		"secret argument":   append(add, testPassword),
		"no alias":          {"account", "add", "--site", "https://example.com"},
		"bad alias":         {"account", "add", "a/b", "--site", "https://example.com"},
		"no origin":         {"account", "add", "site"},
		"bare word origin":  {"account", "add", "site", "--site", testPassword},
		"wildcard origin":   {"account", "add", "site", "--site", "https://*." + testPassword},
		"secret alias":      {"account", "add", "a/" + testPassword},
		"http not allowed":  {"account", "add", "site", "--site", "http://dev.example"},
		"bad url":           {"account", "list", "--url", "example.com"},
		"url password":      {"account", "list", "--url", "https://bob:" + testPassword + "@example.com:x/"},
		"origin password":   {"account", "add", "site", "--site", "https://bob:" + testPassword + "@example.com"},
		"empty url":         {"account", "list", "--url="},
		"list argument":     {"account", "list", "site"},
		"rm without alias":  {"account", "rm"},
		"unknown command":   {"account", "show"},
		"unknown root":      {"bogus"},
		"old fill command":  {"fill", "login", "site"},
		"two aliases":       {"fill", "site", testPassword},
		"field as argument": {"fill", "site", "--only", "username", testPassword},
		"unknown field":     {"fill", "site", "--only", "username,pin=" + testPassword},
		"value as a name":   {"account", "add", "site", "--site", "https://example.com", "--secret-field", "pin=" + testPassword},
		"field twice": {"account", "add", "site", "--site", "https://example.com",
			"--field", "PIN=1", "--secret-field", "pin"},
		"empty only":        {"fill", "site", "--only="},
		"empty alias":       {"fill", ""},
		"empty target":      {"fill", "site", "--target="},
		"both submits":      {"fill", "site", "--submit", "--no-submit"},
		"fill unknown flag": {"fill", "site", "--bogus"},
		"help topic":        {"help", "bogus"},
		"group help topic":  {"account", "help", "bogus"},
		"completion shell":  {"completion", "bogus"},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			// What is left out is asked for only at a terminal.
			h.prompt.noTerminal = name == "no alias" || name == "no origin"
			opened := 0
			h.deps.OpenStore = func(vault.Options) (vault.Store, error) { opened++; return h.store, nil }
			out, _ := h.run(t, ExitUsage, append([]string{"--json"}, args...)...)
			var env errorEnvelope
			if err := json.Unmarshal([]byte(out), &env); err != nil || env.Error.Code != "usage" {
				t.Fatalf("stdout = %q (%v)", out, err)
			}
			h.run(t, ExitUsage, args...)
			if len(h.prompt.asked) != 0 || len(h.bound) != 0 || opened != 0 {
				t.Fatalf("prompted %v, opened browsers %v, opened the store %d times", h.prompt.asked, h.bound, opened)
			}
		})
	}

	// Every spelling of --json decides the form, before or after the failure.
	for line, wantJSON := range map[string]bool{
		"--json=true version x":                 true,
		"version x -j=true":                     true,
		"--bogus --json=true":                   true,
		"--json=false version x":                false,
		"version -- --json":                     false,
		"---json version":                       false,
		"account list --url --json":             true,
		"account list --bogus --url --json":     true,
		"version --url --json":                  true,
		"fill site --bogus --cdp-endpoint=x -j": true,
	} {
		out, errOut := newHarness(t).run(t, ExitUsage, strings.Fields(line)...)
		if strings.HasPrefix(out, `{"error":{"code":"usage"`) != wantJSON || (errOut == "") != wantJSON {
			t.Errorf("%s: stdout=%q stderr=%q, want JSON %v", line, out, errOut, wantJSON)
		}
	}

	h := newHarness(t)
	h.prompt.noTerminal = true
	_, errOut := h.run(t, ExitUsage, add...)
	if !strings.Contains(errOut, "terminal") || len(h.prompt.asked) != 0 {
		t.Fatalf("without a terminal: stderr=%q asked=%v", errOut, h.prompt.asked)
	}
}

func TestFill(t *testing.T) {
	h := newHarness(t)
	h.add(t, "site", "https://example.com", testSeed)

	want := `{"alias":"site","target":"P1","origin":"https://example.com","filled":["username","password"],"submitted":true,"steps":1,"ended":"done"}` + "\n"
	for _, args := range [][]string{{"fill", "site", "--json"}, {"fill", "--json"}} {
		out, errOut := h.run(t, ExitOK, args...)
		if out != want || errOut != "" {
			t.Fatalf("%v = %q %q, want %q", args, out, errOut, want)
		}
	}
	if !strings.Contains(strings.Join(h.browser.sent, ""), testPassword) {
		t.Fatal("the password never reached the page")
	}

	h.browser.sent = nil
	out, _ := h.run(t, ExitOK, "fill", "site", "--only", "totp", "--target", "T9")
	if want := "Filled totp of account \"site\" on https://example.com (target T9), not submitted\n"; out != want {
		t.Fatalf("totp = %q, want %q", out, want)
	}
	if h.browser.opened != "T9" || strings.Contains(strings.Join(h.browser.sent, ""), `"submit",`) {
		t.Fatalf("opened %q, calls %v", h.browser.opened, h.browser.sent)
	}

	// Each flag overrides the default; a repeated field counts once.
	both := `["username","password"]`
	for args, tc := range map[string]struct {
		filled    string
		submitted bool
	}{
		"--only password,username --only password --submit": {both, true},
		"--only password": {`["password"]`, false},
		"--no-submit":     {both, false},
		"--submit=false":  {both, false},
	} {
		h.browser.sent = nil
		out, _ := h.run(t, ExitOK, append([]string{"--json", "fill", "site"}, strings.Fields(args)...)...)
		if !strings.Contains(out, `"filled":`+tc.filled+`,"submitted":`+strconv.FormatBool(tc.submitted)) ||
			strings.Contains(strings.Join(h.browser.sent, ""), `"submit",`) != tc.submitted {
			t.Fatalf("%s = %q, calls %v", args, out, h.browser.sent)
		}
	}
}

// A flag beats both variables, a variable beats the file, the file beats the
// default, and two of a kind are refused before any browser is opened.
func TestBindingPrecedence(t *testing.T) {
	t.Chdir(t.TempDir())
	h := newHarness(t)
	h.add(t, "site", "https://example.com", "")
	const endpoint, other = "http://127.0.0.1:9222", "http://[::1]:9333"
	dir := func(name string) string {
		abs, err := filepath.Abs(name)
		if err != nil {
			t.Fatal(err)
		}
		return "the browser for profile " + abs
	}
	at := func(url string) string { return "the browser at CDP endpoint " + url }

	for _, tc := range []struct {
		name        string
		envEndpoint string
		envDir      string
		file        string // under browser: in the configuration file
		args        []string
		want        string // the bound browser; empty for a usage error
	}{
		{name: "default", want: dir(".acred/profile")},
		{name: "endpoint key", file: "{cdp-endpoint: '" + endpoint + "'}", want: at(endpoint)},
		{name: "directory key", file: "{user-data-dir: file}", want: dir("file")},
		{name: "endpoint variable over directory key", envEndpoint: endpoint, file: "{user-data-dir: file}", want: at(endpoint)},
		{name: "directory variable over endpoint key", envDir: "env", file: "{cdp-endpoint: '" + other + "'}", want: dir("env")},
		{name: "directory flag over endpoint key", file: "{cdp-endpoint: '" + other + "'}", args: []string{"--user-data-dir", "flag"}, want: dir("flag")},
		{name: "endpoint flag over directory key", file: "{user-data-dir: file}", args: []string{"--cdp-endpoint", endpoint}, want: at(endpoint)},
		{name: "two keys", file: "{user-data-dir: file, cdp-endpoint: '" + endpoint + "'}"},
		{name: "two keys under a flag", file: "{user-data-dir: file, cdp-endpoint: '" + endpoint + "'}", args: []string{"--user-data-dir", "flag"}},
		{name: "endpoint variable", envEndpoint: endpoint, want: at(endpoint)},
		{name: "directory variable", envDir: "env", want: dir("env")},
		{name: "endpoint flag", args: []string{"--cdp-endpoint", endpoint}, want: at(endpoint)},
		{name: "directory flag", args: []string{"--user-data-dir", "flag"}, want: dir("flag")},
		{name: "directory flag over endpoint variable", envEndpoint: endpoint, args: []string{"--user-data-dir", "flag"}, want: dir("flag")},
		{name: "endpoint flag over directory variable", envDir: "env", args: []string{"--cdp-endpoint", endpoint}, want: at(endpoint)},
		{name: "endpoint flag over its variable", envEndpoint: other, args: []string{"--cdp-endpoint", endpoint}, want: at(endpoint)},
		{name: "flag over both variables", envEndpoint: other, envDir: "env", args: []string{"--user-data-dir", "flag"}, want: dir("flag")},
		{name: "two flags", args: []string{"--cdp-endpoint", endpoint, "--user-data-dir", "flag"}},
		{name: "two variables", envEndpoint: endpoint, envDir: "env"},
		{name: "empty endpoint flag", envDir: "env", args: []string{"--cdp-endpoint="}},
		{name: "empty directory flag", args: []string{"--user-data-dir="}},
		{name: "malformed endpoint", args: []string{"--cdp-endpoint", "127.0.0.1:9222"}},
		{name: "user info", envEndpoint: "http://ann:" + testPassword + "@127.0.0.1:9222"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, only := range []string{"", "totp"} {
				t.Setenv("ACRED_CDP_ENDPOINT", tc.envEndpoint)
				t.Setenv("ACRED_USER_DATA_DIR", tc.envDir)
				if tc.file != "" {
					writeConfig(t, "browser: "+tc.file+"\n")
				} else {
					t.Setenv("ACRED_CONFIG", "")
				}
				h.bound = nil
				args := append([]string{"fill", "site", "--no-submit"}, tc.args...)
				if only != "" {
					args = append(args, "--only", only)
				}
				if tc.want == "" {
					h.run(t, ExitUsage, args...)
					if len(h.bound) != 0 {
						t.Fatalf("opened %v", h.bound)
					}
					continue
				}
				// The account has no TOTP, so filling it fails once the browser is
				// open, without taking a period from the queue.
				code := ExitOK
				if only != "" {
					code = ExitError
				}
				h.run(t, code, args...)
				if len(h.bound) != 1 || h.bound[0].String() != tc.want {
					t.Fatalf("%v: bound %v, want %s", args, h.bound, tc.want)
				}
			}
		})
	}
}

func TestFillRefusals(t *testing.T) {
	h := newHarness(t)
	h.add(t, "site", "https://example.com", "")

	out, _ := h.run(t, ExitError, "--json", "fill", "site", "--only", "totp")
	if !strings.Contains(out, `"code":"no_value"`) || !strings.Contains(out, `"field":"totp"`) {
		t.Fatalf("totp = %q", out)
	}

	// A name the account does not have, which may be a secret, is not repeated.
	out, _ = h.run(t, ExitError, "--json", "fill", "site", "--only", testPassword)
	if !strings.Contains(out, `"code":"no_value"`) {
		t.Fatalf("unknown name = %q", out)
	}

	h.browser.pages = append(h.browser.pages, fill.Page{ID: "P2", URL: "https://example.com/"})
	out, _ = h.run(t, ExitError, "--json", "fill", "site")
	var env errorEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if candidates, _ := env.Error.Details["candidates"].([]any); env.Error.Code != "ambiguous_tab" || len(candidates) != 2 {
		t.Fatalf("login = %q", out)
	}
	out, errOut := h.run(t, ExitError, "fill", "site")
	if out != "" || !strings.Contains(errOut, "(ambiguous_tab)") ||
		!strings.Contains(errOut, `{"id":"P2","url":"https://example.com/"}`) {
		t.Fatalf("human: stdout=%q stderr=%q", out, errOut)
	}

	out, errOut = h.run(t, ExitError, "fill")
	if out != "" || !strings.Contains(errOut, "(ambiguous_account)") ||
		!strings.Contains(errOut, `{"alias":"site","id":"P2","url":"https://example.com/"}`) {
		t.Fatalf("human: stdout=%q stderr=%q", out, errOut)
	}

	// A wrong alias is reported as such with no browser.
	h.deps.OpenBrowser = func(context.Context, Binding) (Browser, error) { return nil, errors.New("not running") }
	out, _ = h.run(t, ExitError, "--json", "fill", "nobody")
	if !strings.Contains(out, `"code":"unknown_account"`) {
		t.Fatalf("wrong alias = %q", out)
	}

	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return nil, errors.New("locked") }
	h.run(t, ExitError, "fill", "site")
}

func TestNamedFieldCommands(t *testing.T) {
	h := newHarness(t)
	// The last answer is the secret field, asked for after the seed.
	h.prompt.answers = []string{"ann", testPassword, "", "pin-4321-secret"}
	out, errOut := h.run(t, ExitOK, "--json", "account", "add", "aws", "--site", "https://example.com",
		"--field", "company=Acme, Inc. = 1", "--secret-field", "pin")
	if !strings.Contains(out, `"fields":["username","password","company","pin"],"values":{"company":"Acme, Inc. = 1"}`) {
		t.Fatalf("add = %q", out)
	}
	listed, listedErr := h.run(t, ExitOK, "account", "list")
	if !strings.Contains(listed, `username,password,company="Acme, Inc. = 1",pin`) {
		t.Fatalf("list = %q", listed)
	}
	filled, filledErr := h.run(t, ExitOK, "--json", "fill", "aws", "--only", "PIN")
	if !strings.Contains(filled, `"filled":["pin"]`) {
		t.Fatalf("fill = %q", filled)
	}
	if strings.Contains(out+errOut+listed+listedErr+filled+filledErr, "pin-4321-secret") {
		t.Fatal("output holds the secret field's value")
	}
}

// A person at a terminal is shown usernames. An agent is not: neither MCP nor
// --json nor a pipe holds one. No listing reads a secret or runs a command.
func TestUsernamesAreForPeople(t *testing.T) {
	const stored, kept = "stored-user@example.com", "secret-kept-user"
	h := newHarness(t)
	h.prompt.answers = []string{strings.Repeat("x", 513), stored, testPassword, ""}
	h.run(t, ExitOK, "account", "add", "literal", "--site", "https://example.com")
	if said := strings.Join(h.prompt.said, "\n"); !strings.Contains(said, "at most 512 bytes") || strings.Contains(said, "xxx") {
		t.Fatalf("said = %q", said)
	}
	ran := filepath.Join(t.TempDir(), "ran")
	h.prompt.answers = []string{testPassword, ""}
	h.approveSaves()
	h.run(t, ExitOK, "account", "add", "command", "--site", "https://example.com", "--username-command", "touch "+ran)
	// Saved when the secret held the username.
	meta := `{"origins":["https://example.com"],"fields":["username","password"],"created_via":"cli","saved_at":"2026-01-01T00:00:00Z"}`
	sec := `{"username":"` + kept + `","password":"` + testPassword + `"}` // gitleaks:allow (test fixture)
	if err := h.store.Put(t.Context(), "old", []byte(meta), []byte(sec)); err != nil {
		t.Fatal(err)
	}
	if meta, sec, err := h.store.Get(t.Context(), "literal"); err != nil || !strings.Contains(string(meta), stored) ||
		strings.Contains(string(sec), stored) {
		t.Fatalf("the username is not in the metadata alone: %s, %v", meta, err)
	}

	store := &secretReads{Store: h.store}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return store, nil }
	terminal := false
	h.deps.IsTerminal = func(io.Writer) bool { return terminal }
	hidden := func(what, got string) {
		t.Helper()
		for _, username := range []string{stored, kept, "from a command", "USERNAME"} {
			if strings.Contains(got, username) {
				t.Fatalf("%s holds %q: %s", what, username, got)
			}
		}
	}
	out, _ := h.run(t, ExitOK, "account", "list")
	hidden("a list to a pipe", out)
	terminal = true
	out, _ = h.run(t, ExitOK, "account", "list")
	var columns []string
	for line := range strings.Lines(out) {
		columns = append(columns, strings.Join(strings.Fields(line), " "))
	}
	want := []string{
		"NAME USERNAME SITES FIELDS AGENTS CREATED_VIA",
		"command from a command https://example.com username,password allow cli",
		"literal " + stored + " https://example.com username,password allow cli",
		"old https://example.com username,password allow cli",
	}
	if !slices.Equal(columns, want) {
		t.Fatalf("list = %q", out)
	}
	out, _ = h.run(t, ExitOK, "--json", "account", "list")
	hidden("account list --json", out)

	s := serveMCP(t, h.deps, "--allow-save", "*", "--allow-overwrite")
	hidden("list_accounts", s.call(t, false, "list_accounts", nil))
	if store.n != 0 {
		t.Fatalf("listing read %d secrets", store.n)
	}
	hidden("save_account", s.call(t, false, "save_account", map[string]any{
		"alias": "literal", "origins": []string{"https://example.com"}, "username": stored, "password": testPassword,
	}))
	refused := saveArgs("long", "https://example.com")
	refused["username"] = stored + "\n"
	if got := s.call(t, true, "save_account", refused); !strings.Contains(got, "control characters") {
		t.Fatalf("save_account = %s", got)
	} else {
		hidden("a refusal", got)
	}
	refused = saveArgs("long", "https://example.com")
	refused["password"] = testPassword + "\n"
	if got := s.call(t, true, "save_account", refused); !strings.Contains(got, "a password has no control characters") {
		t.Fatalf("save_account = %s", got)
	} else {
		hidden("a refusal", got)
	}
	// The one read is of the account saved over, whose password is kept.
	if _, err := os.Stat(ran); store.n != 1 || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read %d secrets; command: %v", store.n, err)
	}

	out, _ = h.run(t, ExitOK, "--json", "fill", "old")
	hidden("fill", out)
	if !strings.Contains(strings.Join(h.browser.sent, "\n"), `"username":"`+kept+`"`) {
		t.Fatalf("the username in the secret was not filled: %v", h.browser.sent)
	}
	h.run(t, ExitOK, "account", "rm", "old", "--yes")
}
