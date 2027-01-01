package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/tui"
	"github.com/brettinternet/acred/internal/vault"
)

// secretGuard is a store that fails the test if a secret is read while it may not be.
type secretGuard struct {
	*vault.MemoryStore
	t       *testing.T
	allowed *bool
}

func (s secretGuard) Get(ctx context.Context, alias string) ([]byte, []byte, error) {
	if !*s.allowed {
		s.t.Error("the secret was read")
	}
	return s.MemoryStore.Get(ctx, alias)
}

// answers is a Confirmer that records what it was asked.
type revealAnswers struct {
	asked []confirm.Change
	err   error
	then  func() // run as the person approves
}

func (a *revealAnswers) Confirm(_ context.Context, change confirm.Change) error {
	a.asked = append(a.asked, change)
	if a.err == nil && a.then != nil {
		a.then()
	}
	return a.err
}

// A password or secret field is handed out only as tui.reveal allows, and
// without that no secret is read and no command runs.
func TestRevealTakesAnApproval(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ran := filepath.Join(t.TempDir(), "ran")
	memory := &vault.MemoryStore{}
	if err := (&vault.Service{Store: memory}).Save(t.Context(), vault.Account{
		Alias: "site", Origins: []string{"https://example.com"}, Username: "ann",
		PasswordCommand: "touch " + vault.ShellQuote(ran) + "; echo made-up",
		Values:          map[string]string{"account": "1234"},
		SecretValues:    map[string]string{"pin": "0000"}, // gitleaks:allow (test fixture)
		CreatedVia:      vault.CreatedViaCLI,
	}, false); err != nil {
		t.Fatal(err)
	}
	allowed := false
	deps := Dependencies{
		OpenStore: func(vault.Options) (vault.Store, error) { return secretGuard{memory, t, &allowed}, nil },
	}
	untouched := func() {
		t.Helper()
		if _, err := os.Stat(ran); !errors.Is(err, os.ErrNotExist) {
			t.Error("the command ran")
		}
	}
	refused := func(what string, client tuiClient, why string) {
		t.Helper()
		for _, field := range []string{"password", "pin"} {
			_, err := client.Reveal(t.Context(), "site", field, time.Time{}, false)
			if !acrederr.IsCode(err, acrederr.NotPermitted) || !strings.Contains(err.Error(), why) {
				t.Errorf("%s: %s = %v", what, field, err)
			}
		}
		untouched()
	}
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	person := &revealAnswers{}
	deps.Confirmer = person

	refused("deny", tuiClient{deps: deps, reveals: revealDeny}, "tui.reveal is deny")
	refused("no setting", tuiClient{deps: deps}, "tui.reveal")
	for _, variable := range []string{"SSH_CONNECTION", "SSH_TTY"} {
		t.Setenv(variable, "there")
		refused(variable, tuiClient{deps: deps, reveals: revealConfirm}, "over SSH · set tui.reveal to allow")
		t.Setenv(variable, "")
	}
	if len(person.asked) != 0 {
		t.Fatalf("asked %+v", person.asked)
	}
	refused("nobody to ask", tuiClient{deps: Dependencies{OpenStore: deps.OpenStore}, reveals: revealConfirm},
		"set tui.reveal to allow")
	person.err = confirm.ErrUnavailable
	refused("unavailable", tuiClient{deps: deps, reveals: revealConfirm}, "set tui.reveal to allow")
	person.err = errors.New("cancelled by the person")
	refused("declined", tuiClient{deps: deps, reveals: revealConfirm}, "not approved")

	// A username and a further field that is not secret are never asked about.
	person.asked = nil
	for field, want := range map[string]string{"username": "ann", "account": "1234"} {
		got, err := tuiClient{deps: deps, reveals: revealDeny}.Reveal(t.Context(), "site", field, time.Time{}, false)
		if err != nil || got.Value != want || got.Secret {
			t.Errorf("%s = %+v, %v", field, got, err)
		}
	}
	untouched()

	// An approval comes before the secret.
	person.err, person.then = nil, func() { allowed = true }
	got, err := tuiClient{deps: deps, reveals: revealConfirm}.Reveal(t.Context(), "site", "password", time.Time{}, true)
	if err != nil || got.Value != "made-up" || !got.Secret {
		t.Fatalf("approved = %+v, %v", got, err)
	}
	want := confirm.Change{Operation: confirm.Show, Alias: "site", Field: "password"}
	if len(person.asked) != 1 || person.asked[0].Operation != want.Operation ||
		person.asked[0].Alias != want.Alias || person.asked[0].Field != want.Field {
		t.Fatalf("asked %+v", person.asked)
	}
	person.asked, allowed = nil, true
	got, err = tuiClient{deps: deps, reveals: revealAllow}.Reveal(t.Context(), "site", "pin", time.Time{}, false)
	if err != nil || got.Value != "0000" || len(person.asked) != 0 {
		t.Fatalf("allow = %+v, %v, asked %d", got, err, len(person.asked))
	}

	// View says what is there, runs no command, and marks what cannot be had.
	if err := os.Remove(ran); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSH_TTY", "/dev/ttys999")
	values, _, err := tuiClient{deps: deps, reveals: revealConfirm}.View(t.Context(), "site")
	untouched()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range values {
		if v.Secret != (v.Name == "password" || v.Name == "pin") || v.Off != v.Secret ||
			v.Command != (v.Name == "password") || v.Secret && v.Value != "" {
			t.Errorf("view of %s = %+v", v.Name, v)
		}
	}
}

// Only a person's clients may view or reveal, and the grant that the extension
// saves with reveals nothing.
func TestRevealIsOutsideOtherGrants(t *testing.T) {
	deps := Dependencies{OpenStore: func(vault.Options) (vault.Store, error) {
		t.Fatal("the store was opened")
		return nil, nil
	}}
	for name, g := range map[string]grant{
		"mcp": mcpGrant(savePolicy{unrestricted: true}), "terminal": terminalGrant,
		"extension": deps.extensionGrant(saveAllow),
	} {
		ops := operations{deps, g}
		if name != "extension" {
			if _, err := ops.view(t.Context(), "site"); !acrederr.IsCode(err, acrederr.NotPermitted) {
				t.Errorf("%s view = %v", name, err)
			}
		}
		if _, err := ops.reveal(t.Context(), confirm.Copy, "site", "password", time.Time{}, time.Time{}); !acrederr.IsCode(err, acrederr.NotPermitted) {
			t.Errorf("%s reveal = %v", name, err)
		}
	}
}

// A code handed to a person is not one that a fill sends, and asking again
// takes no further period.
func TestRevealedCodeTakesItsOwnPeriod(t *testing.T) {
	h := newHarness(t)
	h.add(t, "example", "https://example.com", "JBSWY3DPEHPK3PXP")
	now := time.Unix(1_700_000_010, 0) // the start of a period
	h.deps.Queue = &totp.Queue{CacheDir: t.TempDir(), Now: func() time.Time { return now }}
	h.deps.codes = &codes{}
	client := tuiClient{deps: h.deps}

	// With less than 10 seconds left, the code of the next period is waited for.
	now = now.Add(21 * time.Second)
	waiting, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if got, err := client.Reveal(waiting, "example", "totp", time.Time{}, false); err == nil {
		t.Fatalf("9 seconds from its end = %+v", got)
	}
	now = now.Add(-21 * time.Second)
	h.deps.Queue.CacheDir = t.TempDir()

	first, err := client.Reveal(t.Context(), "example", "totp", time.Time{}, false)
	if err != nil || len(first.Value) != 6 || first.Until.Sub(now) != 30*time.Second {
		t.Fatalf("first = %+v, %v", first, err)
	}
	now = now.Add(5 * time.Second)
	again, err := client.Reveal(t.Context(), "example", "totp", time.Time{}, true)
	if err != nil || again != first {
		t.Fatalf("again = %+v, %v", again, err)
	}
	// The next period, which a fill takes, begins in 25 seconds.
	reservation, err := h.deps.Queue.Reserve("example", 30*time.Second)
	if err != nil || !reservation.Start.Equal(first.Until) {
		t.Fatalf("a fill is given %v, %v", reservation, err)
	}
}

// The flag is over the variable over the file, and a bad value is not repeated.
func TestRevealSetting(t *testing.T) {
	h := newHarness(t)
	t.Chdir(t.TempDir())
	config := filepath.Join(t.TempDir(), "config.yaml")
	for _, tc := range []struct {
		flag           []string
		variable, file string
		want           string
	}{
		{want: revealConfirm},
		{file: "deny", want: revealDeny},
		{file: "deny", variable: "allow", want: revealAllow},
		{variable: "allow", flag: []string{"--reveal", "deny"}, want: revealDeny},
		{variable: "s3cret-typed"},
		{flag: []string{"--reveal", "s3cret-typed"}},
		{flag: []string{"--reveal", ""}, variable: "allow"},
	} {
		t.Setenv("ACRED_CONFIG", "")
		if tc.file != "" {
			if err := os.WriteFile(config, []byte("tui:\n  reveal: "+tc.file+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("ACRED_CONFIG", config)
		}
		t.Setenv(revealEnv, tc.variable)
		var got string
		var failed error
		cmd := tuiCommand(h.deps, &bytes.Buffer{})
		cmd.Action = configured(func(ctx context.Context, c *urfave.Command) error {
			got, failed = revealSetting(ctx, c)
			return nil
		}, false)
		if err := cmd.Run(t.Context(), append([]string{"tui"}, tc.flag...)); err != nil {
			t.Fatal(err)
		}
		if got != tc.want || (failed == nil) != (tc.want != "") {
			t.Errorf("%+v = %q, %v", tc, got, failed)
		}
		if failed != nil && (strings.Contains(failed.Error(), "s3cret") || !strings.Contains(strings.ToLower(failed.Error()), "reveal")) {
			t.Errorf("%+v says %v", tc, failed)
		}
	}
}

// The setting for agents is not a person's: tui.reveal alone decides. A passkey
// is never handed out.
func TestRevealIgnoresTheSettingForAgents(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	memory := &vault.MemoryStore{}
	service := &vault.Service{Store: memory}
	client := tuiClient{
		deps:    Dependencies{OpenStore: func(vault.Options) (vault.Store, error) { return memory, nil }},
		reveals: revealAllow,
	}
	for _, agents := range []string{vault.AgentsConfirm, vault.AgentsDeny} {
		if err := service.Save(t.Context(), vault.Account{
			Alias: agents, Origins: []string{"https://example.com"}, Password: "made-up", // gitleaks:allow (test fixture)
			Agents: agents, CreatedVia: vault.CreatedViaCLI,
		}, false); err != nil {
			t.Fatal(err)
		}
		summary, err := service.Lookup(t.Context(), agents)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := service.SetPasskey(t.Context(), summary, &vault.Passkey{
			RPID: "example.com", CredentialID: []byte("id"), Algorithm: -7,
			UserHandle: []byte("user"), PrivateKey: []byte("not a key"), // gitleaks:allow (test fixture)
		}); err != nil {
			t.Fatal(err)
		}
		if got, err := client.Reveal(t.Context(), agents, "password", time.Time{}, false); err != nil || got.Value != "made-up" {
			t.Errorf("%s: password = %+v, %v", agents, got, err)
		}
		values, _, err := client.View(t.Context(), agents)
		if err != nil {
			t.Fatal(err)
		}
		passkey := slices.IndexFunc(values, func(v tui.Value) bool { return v.Name == vault.FieldPasskey })
		if passkey < 0 || !values[passkey].Off || values[passkey].Value != "" {
			t.Errorf("%s: view = %+v", agents, values)
		}
		if _, err := client.Reveal(t.Context(), agents, vault.FieldPasskey, time.Time{}, false); !acrederr.IsCode(err, acrederr.NoValue) {
			t.Errorf("%s: passkey = %v", agents, err)
		}
	}
}

// A kept code is handed out only while it is valid, which a clock that was set
// back does not extend, and is gone once it ends.
func TestKeptCodeEnds(t *testing.T) {
	const period = 30 * time.Second
	c, key, now := &codes{}, codeOf{alias: "work"}, time.Now().Round(0)
	c.put(key, revealed{Until: now.Add(period)}, time.Hour)
	for at, want := range map[time.Duration]bool{
		0: true, period - time.Second: true, period: false, -time.Second: false, -2 * time.Hour: false,
	} {
		if _, ok := c.get(key, now.Add(at), period); ok != want {
			t.Errorf("after %v: kept %v", at, ok)
		}
	}
	c.put(key, revealed{Until: now}, time.Millisecond)
	for deadline := time.Now().Add(answerWithin); ; time.Sleep(time.Millisecond) {
		c.mu.Lock()
		kept := len(c.given)
		c.mu.Unlock()
		if kept == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("an ended code is still held")
		}
	}
}
