package cli

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// secretCounter counts the reads of an item, which holds its secret.
type secretCounter struct {
	*vault.MemoryStore
	reads *int
}

func (s secretCounter) Get(ctx context.Context, alias string) ([]byte, []byte, error) {
	*s.reads++
	return s.MemoryStore.Get(ctx, alias)
}

func saveAll(t *testing.T, store vault.Store, accounts ...vault.Account) {
	t.Helper()
	service := &vault.Service{Store: store}
	for _, a := range accounts {
		a.CreatedVia = vault.CreatedViaCLI
		if err := service.Save(t.Context(), a, true); err != nil {
			t.Fatal(err)
		}
	}
}

// export runs export and checks that no output holds a secret.
func (h *harness) export(t *testing.T, wantCode int, path string, answer ...string) string {
	t.Helper()
	h.prompt.answers, h.prompt.prompts, h.prompt.said = answer, nil, nil
	out, errOut := h.run(t, wantCode, "export", path)
	all := out + errOut + strings.Join(h.prompt.prompts, "\n") + strings.Join(h.prompt.said, "\n")
	for _, value := range []string{testPassword, testSeed, "4321-secret", "from-command"} {
		if strings.Contains(all, value) {
			t.Fatalf("output holds the value %q: %s", value, all)
		}
	}
	return all
}

func manySites(n int) []string {
	sites := make([]string, n)
	for i := range sites {
		sites[i] = fmt.Sprintf("https://host%d.example", i)
	}
	return sites
}

func TestExportIsReadBackByImport(t *testing.T) {
	h, confirmer := backupHarness(t)
	usual, err := parseSeed(testSeed)
	if err != nil {
		t.Fatal(err)
	}
	unusual, err := totp.New([]byte("another seed here"), totp.SHA512, 8, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	want := []vault.Account{
		{
			Alias:    "bank",
			Origins:  []string{"https://bank.example", "http://intranet.example", "http://localhost:3000", "http://[::1]:8080"},
			Username: "ann@example.com", Password: testPassword, TOTP: usual,
			Values:       map[string]string{"company": "initech"},
			SecretValues: map[string]string{"pin": "4321-secret"}, // gitleaks:allow (test fixture)
			Match:        map[string]string{"https://bank.example": vault.MatchHost},
			// A page that a person set is kept, whatever its path says.
			Page: "http://intranet.example/accounts",
		},
		// As much as a save takes.
		{
			Alias: "limits", Origins: manySites(vault.MaxSites), Password: strings.Repeat("p", vault.MaxSecretLength),
			Page: "https://host99.example/account",
		},
		{Alias: "work@shop", Origins: []string{"https://shop.example:8443"}, Password: `<a&"b> é`, TOTP: &unusual}, // gitleaks:allow (test fixture)
	}
	saveAll(t, h.store, want...)
	path := filepath.Join(t.TempDir(), "accounts.json")
	all := h.export(t, ExitOK, path, "y")
	mustContain(t, all, "not encrypted", "the choice of host for the site https://bank.example (1): bank",
		"Exported 3 accounts to "+path, "acred backup")
	if asked := (confirm.Change{Operation: confirm.Export, Accounts: 3}); len(confirmer.asked) != 1 ||
		!reflect.DeepEqual(confirmer.asked[0], asked) {
		t.Fatalf("asked %+v", confirmer.asked)
	}
	if text, err := confirmer.asked[0].Text(); err != nil || text != "write all 3 accounts to a file that is not encrypted" {
		t.Fatalf("Text = %q, %v", text, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode() != fs.FileMode(0o600) {
		t.Fatalf("file = %v, %v", info, err)
	}
	if left, err := os.ReadDir(filepath.Dir(path)); err != nil || len(left) != 1 {
		t.Fatalf("left beside the export: %v, %v", left, err)
	}

	to := importHarness(t)
	to.importRun(t, ExitOK, []string{"y"}, path, "--allow-http")
	for _, account := range want {
		got := to.whole(t, account.Alias)
		// The other manager has one kind of text field, which import keeps secret.
		fields := maps.Clone(account.SecretValues)
		if fields == nil {
			fields = map[string]string{}
		}
		maps.Copy(fields, account.Values)
		gotFields := maps.Clone(got.SecretValues)
		if gotFields == nil {
			gotFields = map[string]string{}
		}
		if got.Username != account.Username || got.Password != account.Password ||
			!slices.Equal(got.Origins, account.Origins) || !maps.Equal(gotFields, fields) || got.Page != account.Page {
			t.Errorf("%s read back with other values, sites %q", account.Alias, got.Origins)
		}
		if !reflect.DeepEqual(got.TOTP, account.TOTP) {
			t.Errorf("%s read back with TOTP %v, want %v", account.Alias, got.TOTP, account.TOTP)
		}
	}
}

func TestExportListsWhatTheFileCannotHoldAndRunsNoCommand(t *testing.T) {
	h, _ := backupHarness(t)
	ran := filepath.Join(t.TempDir(), "ran")
	command := "touch " + ran + "; echo from-command"
	saveAll(t, h.store,
		vault.Account{
			Alias: "half", Origins: []string{"https://*.preview.example.com", "http://localhost:*"}, Username: "ann",
			PasswordCommand: command, TOTPCommand: command, Tokens: map[string]string{"OP_TOKEN": "op-work"},
		},
		vault.Account{Alias: "tool", Origins: []string{"https://tool.example"}, UsernameCommand: command},
	)
	path := filepath.Join(t.TempDir(), "accounts.json")
	all := h.export(t, ExitOK, path, "y")
	mustContain(t, all,
		"the password, which a command prints (1): half",
		"the TOTP code, which a command prints (1): half",
		"the username, which a command prints (1): tool",
		`the token "op-work", which its commands get (1): half`,
		"the site https://*.preview.example.com, a pattern (1): half",
		"the site http://localhost:*, a pattern (1): half",
		"the whole account, which has nothing that the file holds (1): tool",
		"the setting for agents", "Exported 1 account to ")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, not := range []string{"touch", "preview", "localhost", "op-work", "tool"} {
		if strings.Contains(string(data), not) {
			t.Errorf("the file holds %q", not)
		}
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Errorf("a command ran: %v", err)
	}
}

func TestExportRefused(t *testing.T) {
	h, confirmer := backupHarness(t)
	everyKind(t, h.store)
	reads := 0
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) {
		return secretCounter{h.store, &reads}, nil
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "accounts.json")
	none := func(why string) {
		t.Helper()
		if left, err := os.ReadDir(dir); err != nil || len(left) != 0 || reads != 0 {
			t.Errorf("%s: %d secrets read, left %v, %v", why, reads, left, err)
		}
		reads = 0
	}

	h.export(t, ExitError, path, "")
	none("declined at the terminal")
	if len(confirmer.asked) != 0 {
		t.Errorf("declined at the terminal, and asked %+v", confirmer.asked)
	}
	confirmer.yes = false
	h.export(t, ExitError, path, "y")
	none("declined in the dialog")
	confirmer.yes = true
	t.Setenv("ACRED_TUI_REVEAL", "deny")
	mustContain(t, h.export(t, ExitError, path, "y"), "tui.reveal is deny")
	none("deny")
	t.Setenv("ACRED_TUI_REVEAL", "")
	t.Setenv("SSH_CONNECTION", "test")
	mustContain(t, h.export(t, ExitError, path, "y"), "set tui.reveal to allow")
	none("over SSH")
	t.Setenv("SSH_CONNECTION", "")

	h.prompt.answers = nil
	h.run(t, ExitUsage, "--json", "export", path)
	h.run(t, ExitUsage, "export", "-")
	h.deps.IsTerminal = func(io.Writer) bool { return false }
	h.run(t, ExitUsage, "export", path)
	h.deps.IsTerminal = func(io.Writer) bool { return true }
	none("no terminal")

	// A file that is there, or anything else of the name, is left as it was.
	if err := os.WriteFile(path, []byte("kept"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.export(t, ExitError, path)
	h.export(t, ExitError, dir)
	if data, err := os.ReadFile(path); err != nil || string(data) != "kept" || reads != 0 {
		t.Errorf("an existing file = %q, %v, %d secrets read", data, err, reads)
	}

	// An account whose secret cannot be read stops the whole export.
	if err := h.store.Put(t.Context(), "tool", []byte(snapshot(t, h.store)["tool"][0]), []byte("{")); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "accounts.json")
	mustContain(t, h.export(t, ExitError, other, "y"), `account "tool"`, "no file was written")
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Errorf("an export without an account was written: %v", err)
	}
}
