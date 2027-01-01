package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/vault"
)

// An account that cannot be read may be one set to deny, which nothing then
// says. So an agent that gave no name is told neither its name nor its file, and
// a person is told both, with how to remove it.
func TestUnreadableAccountIsNotNamedToAgent(t *testing.T) {
	h := newHarness(t)
	h.deps.OpenStore = vault.Open
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	dir := filepath.Join(root, "vault")
	t.Setenv(storeEnv, vault.StoreFile)
	t.Setenv(storePathEnv, dir)
	t.Setenv(storeKeyEnv, writeTestKey(t, root))
	const site = "https://example.com"
	h.add(t, "bank", site, "")
	h.run(t, ExitOK, "account", "edit", "bank", "--agents", "deny")
	entries, err := filepath.Glob(filepath.Join(dir, "*.acred"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %v (%v)", entries, err)
	}
	bank := entries[0]
	original, err := os.ReadFile(bank)
	if err != nil {
		t.Fatal(err)
	}
	h.add(t, "dev", site, "")
	foreign := filepath.Join(dir, strings.Repeat("a", 64)+".acred")
	token := foreign + "-token"

	for _, tc := range []struct {
		what, file, name string // name is empty where the file shows none
		damage           func() error
	}{
		// The same length, so the file still parses.
		{"changed metadata", bank, "bank", func() error {
			return os.WriteFile(bank, bytes.Replace(original, []byte(`{"`), []byte(`["`), 1), 0o600)
		}},
		{"cut short", bank, "bank", func() error {
			return os.WriteFile(bank, original[:len("acred-file-1\n")+4+len("bank")+2], 0o600)
		}},
		{"foreign", foreign, "", func() error { return os.WriteFile(foreign, []byte("foreign"), 0o600) }},
		{"foreign token", token, "", func() error { return os.WriteFile(token, []byte("foreign"), 0o600) }},
		{"no permission", bank, "", func() error { return os.Chmod(bank, 0) }},
	} {
		if tc.what == "no permission" && os.Geteuid() == 0 {
			continue // root reads it
		}
		if err := tc.damage(); err != nil {
			t.Fatal(err)
		}
		// A server limited to other accounts passes over one that shows its name,
		// and fails at one that does not.
		flags := [][]string{nil}
		// A token file that shows no name is passed over under --account.
		if tc.name == "" && tc.file != token {
			flags = append(flags, []string{"--account", "dev"})
		}
		for _, flags := range flags {
			s := serveMCP(t, h.deps, flags...)
			for _, call := range []struct {
				tool string
				args map[string]any
			}{{"list_accounts", nil}, {"fill", map[string]any{}}, {"fill", map[string]any{"target": "P1"}}} {
				e := s.fail(t, call.tool, call.args)
				text := fmt.Sprint(e.Message, e.Details)
				if strings.Contains(text, "bank") || strings.Contains(text, dir) ||
					!strings.Contains(e.Message, "acred account list --store file") {
					t.Errorf("%s: %s %v: %s", tc.what, call.tool, call.args, text)
				}
			}
		}
		// The command that the agent names shows the person which it is.
		_, errOut := h.run(t, ExitError, "account", "list", "--store", "file")
		for _, want := range []string{tc.file, tc.name} {
			if !strings.Contains(errOut, want) {
				t.Errorf("%s: account list: %s", tc.what, errOut)
			}
		}
		if tc.name != "" && !strings.Contains(errOut, "acred account rm --store file "+tc.name) {
			t.Errorf("%s: account list does not say how to remove it: %s", tc.what, errOut)
		}
		_, _ = os.Remove(foreign), os.Remove(token)
		if err := os.Chmod(bank, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bank, original, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
