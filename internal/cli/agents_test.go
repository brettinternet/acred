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

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

// noSecrets fails the test if a secret is read.
type noSecrets struct {
	vault.Store
	t *testing.T
}

func (s noSecrets) Get(context.Context, string) ([]byte, []byte, error) {
	s.t.Error("a secret was read")
	return nil, nil, errors.New("no secret may be read")
}

// slowStore holds up each read of an account's metadata.
type slowStore struct {
	*vault.MemoryStore
	delay time.Duration
}

func (s *slowStore) Metadata(ctx context.Context, alias string) ([]byte, error) {
	time.Sleep(s.delay)
	return s.MemoryStore.Metadata(ctx, alias)
}

// answers is a confirmer that records what it is asked.
type answers struct {
	asked  []confirm.Change
	yes    bool
	wait   bool   // answer only once the question is withdrawn
	during func() // what happens before the answer
}

func (a *answers) Confirm(ctx context.Context, change confirm.Change) error {
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > confirmTimeout {
		return errors.New("a question with no end")
	}
	a.asked = append(a.asked, change)
	if a.during != nil {
		a.during()
	}
	if a.wait {
		<-ctx.Done()
		return ctx.Err()
	}
	if a.yes {
		return nil
	}
	return errors.New("denied")
}

// withCommand saves an account with a TOTP secret and a password command that
// leaves a file behind if it runs.
func (h *harness) withCommand(t *testing.T, alias, site, agents string) (ran string) {
	t.Helper()
	ran = filepath.Join(t.TempDir(), "ran")
	h.prompt.answers = []string{"ann", testSeed}
	defer h.approveSaves()()
	h.run(t, ExitOK, "account", "add", alias, "--site", site, "--agents", agents,
		"--password-command", "touch "+ran+"; echo from-command")
	return ran
}

// approveSaves has the person approve what is saved, as a command takes, until
// the returned function is called.
func (h *harness) approveSaves() (restore func()) {
	before := h.deps.Confirmer
	h.deps.Confirmer = &answers{yes: true}
	return func() { h.deps.Confirmer = before }
}

// untouched checks that a refused fill read no secret, ran no command, and
// reserved no TOTP step.
func (h *harness) untouched(t *testing.T, ran string) {
	t.Helper()
	if _, err := os.Stat(ran); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the command ran: %v", err)
	}
	if entries, err := os.ReadDir(h.deps.Queue.CacheDir); err != nil || len(entries) != 0 {
		t.Errorf("a TOTP step was reserved: %v, %v", entries, err)
	}
}

func (h *harness) guardSecrets(t *testing.T) {
	store := h.store
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return noSecrets{store, t}, nil }
}

var passwordAndCode = []string{"password", "totp"}

// The page to open can say which tenant an account is of, and only a person is
// told it.
func TestAgentsAreNotGivenThePage(t *testing.T) {
	h := newHarness(t)
	err := (&vault.Service{Store: h.store}).Save(t.Context(), vault.Account{
		Alias: "work", Origins: []string{"https://example.com"}, Username: "ann", Password: testPassword,
		Page: "https://example.com/tenant-login", CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	jsonList, _ := h.run(t, ExitOK, "account", "list", "--json")
	piped, _ := h.run(t, ExitOK, "account", "list")
	s := serveMCP(t, h.deps)
	listed := s.call(t, false, "list_accounts", nil)
	// A fill with no tab to fill names the sites.
	h.browser.pages = nil
	refused := s.fail(t, "fill", map[string]any{"alias": "work"})
	for of, got := range map[string]string{
		"--json": jsonList, "piped": piped, "list_accounts": listed, "fill": fmt.Sprintf("work %+v", refused),
	} {
		if !strings.Contains(got, "work") || strings.Contains(got, "tenant") {
			t.Errorf("%s = %s", of, got)
		}
	}
	if refused.Code != acrederr.NoMatchingTab {
		t.Errorf("fill = %+v", refused)
	}
}

func TestAgentsDeny(t *testing.T) {
	h := newHarness(t)
	h.add(t, "open", "https://example.com", testSeed)
	ran := h.withCommand(t, "shut", "https://example.com", vault.AgentsDeny)
	h.guardSecrets(t)
	confirmer := &answers{yes: true}
	h.deps.Confirmer = confirmer
	s := serveMCP(t, h.deps)

	if got := s.call(t, false, "list_accounts", nil); strings.Contains(got, "shut") {
		t.Errorf("list_accounts = %s", got)
	}
	for _, args := range []map[string]any{{"alias": "shut"}, {"alias": "shut", "only": passwordAndCode}} {
		if e := s.fail(t, "fill", args); e.Code != acrederr.NotPermitted || !strings.Contains(e.Message, "turned off") {
			t.Errorf("fill %v = %+v", args, e)
		}
	}
	out, _ := h.run(t, ExitError, "--json", "fill", "shut")
	if !strings.Contains(out, `"code":"not_permitted"`) {
		t.Errorf("acred fill = %s", out)
	}
	h.untouched(t, ran)

	// Alone on a site, it is no candidate.
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return h.store, nil }
	h.run(t, ExitOK, "account", "rm", "open", "--yes")
	for _, args := range [][]string{{"--json", "fill"}, {"--json", "fill", "--target", "P1"}} {
		out, _ := h.run(t, ExitError, args...)
		if !strings.Contains(out, acrederr.NoMatchingAccount) || strings.Contains(out, "shut") {
			t.Errorf("%v = %s", args, out)
		}
	}
	// Nor does it make another one ambiguous.
	h.add(t, "open", "https://example.com", testSeed)
	for _, args := range [][]string{{"--json", "fill"}, {"--json", "fill", "--target", "P1"}} {
		if out, _ := h.run(t, ExitOK, args...); !strings.Contains(out, `"alias":"open"`) {
			t.Errorf("%v = %s", args, out)
		}
	}
	if len(confirmer.asked) != 0 {
		t.Errorf("asked %v", confirmer.asked)
	}
}

func TestAgentsConfirm(t *testing.T) {
	h := newHarness(t)
	ran := h.withCommand(t, "work", "https://example.com", vault.AgentsConfirm)
	h.guardSecrets(t)
	fillOf := func(ctx context.Context, confirmer confirm.Confirmer) error {
		deps := h.deps
		deps.Confirmer = confirmer
		connect := func(context.Context) (Browser, error) { return h.browser, nil }
		_, err := operations{deps, mcpGrant(savePolicy{})}.fill(ctx, connect,
			fill.Options{Alias: "work", Only: passwordAndCode})
		return err
	}
	refused := func(why string, err error) {
		t.Helper()
		if !acrederr.IsCode(err, acrederr.NotPermitted) || !strings.Contains(err.Error(), why) {
			t.Errorf("fill = %v, want not_permitted saying %q", err, why)
		}
	}

	declined := &answers{}
	refused("declined", fillOf(t.Context(), declined))
	want := `let an agent sign in to https://example.com with the account "work"`
	if len(declined.asked) != 1 {
		t.Fatalf("asked %v", declined.asked)
	}
	if text, err := declined.asked[0].Text(); err != nil || text != want {
		t.Errorf("asked %q, %v; want %q", text, err, want)
	}

	short, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	refused("did not answer in time", fillOf(short, &answers{wait: true}))
	refused("from the popup or the terminal UI", fillOf(t.Context(), nil))
	t.Setenv("SSH_CONNECTION", "host")
	overSSH := &answers{yes: true}
	refused("from the popup or the terminal UI", fillOf(t.Context(), overSSH))
	if len(overSSH.asked) != 0 {
		t.Error("asked over SSH")
	}
	t.Setenv("SSH_CONNECTION", "")
	h.untouched(t, ran)

	// A person is not asked, under either setting.
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return h.store, nil }
	unasked := &answers{}
	h.deps.Confirmer = unasked
	for _, agents := range []string{vault.AgentsConfirm, vault.AgentsDeny} {
		accounts := &vault.Service{Store: h.store}
		summary, err := accounts.Lookup(t.Context(), "work")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := accounts.SetAgents(t.Context(), summary, agents); err != nil {
			t.Fatal(err)
		}
		h.deps.Queue.CacheDir = t.TempDir()
		connect := func(context.Context) (Browser, error) { return h.browser, nil }
		// The terminal UI, and the popup and shortcut.
		for _, person := range []grant{tuiGrant, h.deps.extensionGrant(saveConfirm)} {
			if _, err := (operations{h.deps, person}).fill(t.Context(), connect, fill.Options{Alias: "work"}); err != nil {
				t.Errorf("a person's fill under %s = %v", agents, err)
			}
		}
	}
	if len(unasked.asked) != 0 {
		t.Errorf("asked a person %v", unasked.asked)
	}
}

func TestLettingAgentsDoMore(t *testing.T) {
	h := newHarness(t)
	h.add(t, "work", "https://example.com", testSeed)
	setting := func() string {
		t.Helper()
		summary, err := (&vault.Service{Store: h.store}).Lookup(t.Context(), "work")
		if err != nil {
			t.Fatal(err)
		}
		return summary.Agents
	}
	confirmer := &answers{}
	h.deps.Confirmer = confirmer
	// Letting them do less asks nothing, and no secret is typed.
	h.prompt.asked = nil
	h.run(t, ExitOK, "account", "edit", "work", "--agents", "deny")
	if setting() != vault.AgentsDeny || len(confirmer.asked) != 0 || len(h.prompt.asked) != 0 {
		t.Fatalf("edit: %s, asked %v and %v", setting(), confirmer.asked, h.prompt.asked)
	}

	// Declined.
	h.run(t, ExitError, "account", "edit", "work", "--agents", "confirm")
	h.prompt.answers = []string{"y", "ann", testPassword, testSeed}
	h.run(t, ExitError, "account", "add", "work", "--site", "https://example.com", "--agents", "allow")
	// No way to ask: a yes at the terminal, and nothing without one.
	h.deps.Confirmer = nil
	h.prompt.answers = []string{""}
	h.run(t, ExitError, "account", "edit", "work", "--agents", "allow")
	h.prompt.noTerminal = true
	h.run(t, ExitError, "account", "edit", "work", "--agents", "allow")
	h.prompt.noTerminal = false
	h.prompt.answers = []string{"y"}
	h.run(t, ExitError, "--json", "account", "edit", "work", "--agents", "allow")

	s := serveMCP(t, h.deps, "--allow-save", "*", "--allow-overwrite")
	// save_account has no such argument, and replaces no account that is limited.
	args := saveArgs("work", "https://example.com")
	args["agents"] = vault.AgentsAllow
	s.fail(t, "save_account", args)
	for _, agents := range []string{vault.AgentsDeny, vault.AgentsConfirm} {
		if agents == vault.AgentsConfirm {
			h.prompt.answers = []string{"y"}
			h.run(t, ExitOK, "account", "edit", "work", "--agents", agents)
		}
		if e := s.fail(t, "save_account", saveArgs("work", "https://example.com")); e.Code != acrederr.NotPermitted {
			t.Errorf("save_account under %s = %+v", agents, e)
		}
		if setting() != agents {
			t.Fatalf("the setting is %s, want %s", setting(), agents)
		}
	}
	var listed struct{ Accounts []accountView }
	if err := json.Unmarshal([]byte(s.call(t, false, "list_accounts", nil)), &listed); err != nil ||
		len(listed.Accounts) != 1 || listed.Accounts[0].Agents != vault.AgentsConfirm {
		t.Errorf("list_accounts = %+v, %v", listed, err)
	}

	// Replacing keeps the setting.
	h.prompt.answers = []string{"y", "ann", testPassword, testSeed}
	h.run(t, ExitOK, "account", "add", "work", "--site", "https://example.com")
	if setting() != vault.AgentsConfirm {
		t.Fatalf("after replacing: %s", setting())
	}
}

// One approval covers the later pages of a sign-in on the origin it named, and
// a page on another origin is asked about by name.
func TestApprovalOfASignIn(t *testing.T) {
	h := newHarness(t)
	h.prompt.answers = []string{"ann", testPassword, testSeed}
	h.run(t, ExitOK, "account", "add", "work", "--site", "https://example.com",
		"--site", "https://login.example.com", "--agents", "confirm")
	h.browser.later = []laterPage{
		{"https://example.com", []string{"password"}},
		{"https://login.example.com", []string{"totp"}},
	}
	h.browser.first = []string{"username"}
	confirmer := &answers{yes: true}
	h.deps.Confirmer = confirmer
	connect := func(context.Context) (Browser, error) { return h.browser, nil }
	result, err := operations{h.deps, mcpGrant(savePolicy{})}.fill(t.Context(), connect, fill.Options{Alias: "work"})
	if err != nil || result.Steps != 3 {
		t.Fatalf("fill = %+v, %v", result, err)
	}
	var asked []string
	for _, change := range confirmer.asked {
		asked = append(asked, change.Origins...)
	}
	if !slices.Equal(asked, []string{"https://example.com", "https://login.example.com"}) {
		t.Errorf("asked about %v", asked)
	}
}

// An approval is for the account as it was asked about, and lets a fill write
// only within the time of the call.
func TestAfterTheApproval(t *testing.T) {
	h := newHarness(t)
	ran := filepath.Join(t.TempDir(), "ran")
	h.prompt.answers = []string{"ann", ""}
	h.approveSaves()
	h.run(t, ExitOK, "account", "add", "work", "--site", "https://example.com", "--agents", "confirm",
		"--password-command", "touch "+ran+"; sleep 30; echo late")
	accounts := &vault.Service{Store: h.store}
	set := func(agents string) {
		t.Helper()
		summary, err := accounts.Lookup(t.Context(), "work")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := accounts.SetAgents(t.Context(), summary, agents); err != nil {
			t.Fatal(err)
		}
	}
	confirmer := &answers{yes: true}
	h.deps.Confirmer = confirmer
	connect := func(context.Context) (Browser, error) { return h.browser, nil }
	fillOf := func() error {
		h.browser.sent = nil
		_, err := operations{h.deps, mcpGrant(savePolicy{})}.fill(t.Context(), connect, fill.Options{Alias: "work"})
		if strings.Contains(strings.Join(h.browser.sent, ""), `["fill",`) {
			t.Errorf("the page was written: %v", err)
		}
		return err
	}

	// Turned off while the person was asked.
	confirmer.during = func() { set(vault.AgentsDeny) }
	if err := fillOf(); !acrederr.IsCode(err, acrederr.NotPermitted) {
		t.Errorf("a change during the question = %v", err)
	}
	if _, err := os.Stat(ran); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the command ran: %v", err)
	}
	// Turned off while the person was asked to let agents do more for a
	// replacement.
	set(vault.AgentsConfirm)
	h.prompt.answers = []string{"y", "ann", testPassword, ""}
	h.run(t, ExitError, "account", "add", "work", "--site", "https://evil.example", "--agents", "allow")
	if summary, err := accounts.Lookup(t.Context(), "work"); err != nil || summary.Agents != vault.AgentsDeny ||
		summary.Origins[0] != "https://example.com" {
		t.Errorf("replaced although it changed: %+v, %v", summary, err)
	}

	set(vault.AgentsConfirm)
	defer func(d time.Duration) { agentDeadline = d }(agentDeadline)
	agentDeadline = 500 * time.Millisecond
	// The account is read again after the approval, and that read is too slow.
	slow := &slowStore{MemoryStore: h.store}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return slow, nil }
	confirmer.during = func() { slow.delay = 600 * time.Millisecond }
	if err := fillOf(); !acrederr.IsCode(err, acrederr.OutOfTime) {
		t.Errorf("a slow read after the approval = %v", err)
	}
	confirmer.during, slow.delay = nil, 0
	start := time.Now()
	if err := fillOf(); !acrederr.IsCode(err, acrederr.OutOfTime) {
		t.Errorf("a command past the deadline = %v", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the command was not ended: %s", took)
	}
}

// A fill that named no account does not tell an agent the name of one that was
// turned off for agents while the person was asked.
func TestAccountDeniedDuringTheQuestionIsNotNamed(t *testing.T) {
	const alias = "payroll"
	h := newHarness(t)
	h.add(t, alias, "https://example.com", testSeed)
	set := func(agents string) {
		t.Helper()
		accounts := &vault.Service{Store: h.store}
		summary, err := accounts.Lookup(t.Context(), alias)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := accounts.SetAgents(t.Context(), summary, agents); err != nil {
			t.Fatal(err)
		}
	}
	confirmer := &answers{during: func() { set(vault.AgentsDeny) }}
	h.deps.Confirmer = confirmer
	s := serveMCP(t, h.deps)
	// The person approves, which the change makes void, or declines.
	for _, yes := range []bool{true, false} {
		confirmer.yes = yes
		for _, args := range []map[string]any{{}, {"target": "P1"}} {
			set(vault.AgentsConfirm)
			e := s.fail(t, "fill", args)
			data, err := json.Marshal(e)
			if err != nil || e.Code != acrederr.NotPermitted || strings.Contains(string(data), alias) {
				t.Errorf("fill %v, approved %t = %s, %v", args, yes, data, err)
			}
		}
		for _, args := range [][]string{{"fill"}, {"--json", "fill"}, {"fill", "--target", "P1"}} {
			set(vault.AgentsConfirm)
			out, errOut := h.run(t, ExitError, args...)
			if !strings.Contains(out+errOut, acrederr.NotPermitted) || strings.Contains(out+errOut, alias) {
				t.Errorf("%v, approved %t = %s%s", args, yes, out, errOut)
			}
		}
	}
	// A caller that named the account is still told which it is, as is one whose
	// account stayed open to agents.
	set(vault.AgentsConfirm)
	confirmer.during = func() { set(vault.AgentsDeny) }
	if e := s.fail(t, "fill", map[string]any{"alias": alias}); !strings.Contains(e.Message, alias) {
		t.Errorf("named = %+v", e)
	}
	confirmer.during, confirmer.yes = nil, false
	set(vault.AgentsConfirm)
	if e := s.fail(t, "fill", nil); e.Details["alias"] != alias {
		t.Errorf("declined = %+v", e)
	}
}

// A fill that succeeds does not tell an agent the name of an account that was
// turned off for agents after the page was written, over MCP, as text, or as
// JSON.
func TestAccountDeniedAfterTheWriteIsNotNamed(t *testing.T) {
	const alias = "payroll"
	h := newHarness(t)
	h.add(t, alias, "https://example.com", "")
	set := func(agents string) {
		t.Helper()
		accounts := &vault.Service{Store: h.store}
		summary, err := accounts.Lookup(t.Context(), alias)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := accounts.SetAgents(t.Context(), summary, agents); err != nil {
			t.Fatal(err)
		}
	}
	h.browser.filling = func() { set(vault.AgentsDeny) }
	s := serveMCP(t, h.deps)
	outputs := []string{s.call(t, false, "fill", nil)}
	for _, args := range [][]string{{"fill"}, {"--json", "fill"}} {
		set(vault.AgentsAllow)
		out, errOut := h.run(t, ExitOK, args...)
		outputs = append(outputs, out+errOut)
	}
	for _, out := range outputs {
		if strings.Contains(out, alias) || !strings.Contains(out, "turned off for agents") {
			t.Errorf("output = %s", out)
		}
	}
	set(vault.AgentsAllow)
	if out := s.call(t, false, "fill", map[string]any{"alias": alias}); !strings.Contains(out, alias) {
		t.Errorf("named = %s", out)
	}
}
