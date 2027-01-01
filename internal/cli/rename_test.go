package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// stores makes the harness's store the in-memory one, or a file store, and
// returns it.
var stores = map[string]func(t *testing.T, h *harness) vault.Store{
	"memory": func(_ *testing.T, h *harness) vault.Store { return h.store },
	"file": func(t *testing.T, h *harness) vault.Store {
		dir := t.TempDir()
		store, err := vault.Open(vault.Options{
			Name: vault.StoreFile, Path: filepath.Join(dir, "vault"), KeyFile: writeTestKey(t, dir), CacheDir: dir,
		})
		if err != nil {
			t.Fatal(err)
		}
		h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return store, nil }
		return store
	},
}

// whole is the account under name, as the store has it.
func whole(t *testing.T, store vault.Store, name string) vault.Account {
	t.Helper()
	accounts := &vault.Service{Store: store}
	summary, err := accounts.Lookup(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	account, err := accounts.Reveal(t.Context(), summary)
	if err != nil {
		t.Fatal(err)
	}
	return account
}

func TestRenameKeepsTheAccount(t *testing.T) {
	for kind, open := range stores {
		t.Run(kind, func(t *testing.T) {
			h := newHarness(t)
			store := open(t, h)
			restore := h.approveSaves()
			h.prompt.answers = []string{"made-up-token"}
			h.run(t, ExitOK, "token", "add", "op-work")
			h.prompt.answers = []string{"ann", testSeed, "4321"}
			h.run(t, ExitOK, "account", "add", "github", "--token", "OP_TOKEN=op-work", "--site", "https://example.com",
				"--site", "http://intranet.example", "--allow-http", "--agents", "confirm",
				"--password-command", "echo from-command", "--field", "company=initech", "--secret-field", "pin")
			restore()
			accounts := &vault.Service{Store: store}
			summary, err := accounts.Lookup(t.Context(), "github")
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := accounts.SetPasskey(t.Context(), summary, &vault.Passkey{
				RPID: "example.com", CredentialID: []byte{1}, Algorithm: -48, UserHandle: []byte{2}, PrivateKey: []byte{3},
			}); err != nil {
				t.Fatal(err)
			}
			before := whole(t, store, "github")

			// A change of case alone is a rename like any other.
			for _, step := range [][2]string{{"github", "GitHub"}, {"GitHub", "work"}} {
				out, _ := h.run(t, ExitOK, "account", "edit", step[0], "--name", step[1])
				if want := `Renamed account "` + step[0] + `" to "` + step[1] + "\"\n"; out != want {
					t.Fatalf("output = %q", out)
				}
				// Without the token, which is no account.
				listing, err := accounts.List(t.Context(), "")
				records := listing.Accounts
				if err != nil || len(records) != 1 || records[0].Alias != step[1] {
					t.Fatalf("accounts = %v, %v", records, err)
				}
			}
			after := whole(t, store, "work")
			if after.Tokens["OP_TOKEN"] != "op-work" {
				t.Errorf("the renamed account names the tokens %v", after.Tokens)
			}
			before.Alias, before.SavedAt = after.Alias, after.SavedAt
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("the account changed: %v, then %v", before, after)
			}

			confirmer := &answers{yes: true}
			h.deps.Confirmer = confirmer
			h.run(t, ExitOK, "fill", "work", "--only", "password,totp,company,pin")
			sent := strings.Join(h.browser.sent, "")
			for _, value := range []string{"from-command", "initech", "4321", before.TOTP.CodeAt(3_000_000 / 30)} {
				if !strings.Contains(sent, value) {
					t.Errorf("the fill sent no %q", value)
				}
			}
		})
	}
}

func TestRenameRefused(t *testing.T) {
	for kind, open := range stores {
		t.Run(kind, func(t *testing.T) {
			h := newHarness(t)
			store := open(t, h)
			h.add(t, "github", "https://example.com", testSeed)
			h.add(t, "work", "https://bank.example", "")
			before := []vault.Account{whole(t, store, "github"), whole(t, store, "work")}
			for name, code := range map[string]int{
				"work": ExitError, "": ExitUsage, "..": ExitUsage, "two words": ExitUsage, "a/b": ExitUsage,
				"git\u200bhub": ExitUsage, "github\ufe0f": ExitUsage, "github\u3164": ExitUsage, "-work": ExitUsage,
			} {
				h.run(t, code, "account", "edit", "github", "--name", name)
			}
			h.run(t, ExitUsage, "account", "edit", "github", "--name", "new", "--agents", "deny")
			h.run(t, ExitError, "account", "edit", "absent", "--name", "new")
			after := []vault.Account{whole(t, store, "github"), whole(t, store, "work")}
			if records, err := store.List(t.Context()); err != nil || len(records) != 2 || !reflect.DeepEqual(before, after) {
				t.Fatalf("accounts changed: %v, %v", records, err)
			}
		})
	}
}

// halfStore fails the write or the removal of a rename.
type halfStore struct {
	*vault.MemoryStore
	put, delete bool
	cause       error // of the failed write
}

func (s *halfStore) Put(ctx context.Context, name string, meta, secret []byte) error {
	if s.put {
		return &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "the disk is full", Err: s.cause}
	}
	return s.MemoryStore.Put(ctx, name, meta, secret)
}

func (s *halfStore) Delete(ctx context.Context, name string) error {
	if s.delete {
		return &acrederr.Error{Code: acrederr.StoreDenied, Message: "the keyring is locked"}
	}
	return s.MemoryStore.Delete(ctx, name)
}

func TestRenameFailingHalfway(t *testing.T) {
	h := newHarness(t)
	h.add(t, "github", "https://example.com", testSeed)
	before := whole(t, h.store, "github")
	store := &halfStore{MemoryStore: h.store, put: true}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return store, nil }

	out, _ := h.run(t, ExitError, "--json", "account", "edit", "github", "--name", "work")
	if records, _ := h.store.List(t.Context()); len(records) != 1 || records[0].Alias != "github" || strings.Contains(out, "both") {
		t.Fatalf("a failed write left %v, %s", records, out)
	}
	// Nor does it cost the old name a turn.
	if step := reserve(t, h.deps.Queue, "github"); step != 3_000_000/30 {
		t.Fatalf("the step after a failed write = %d", step)
	}

	// A write that may yet take is not one that changed nothing.
	store.cause = vault.ErrUnsettled
	out, _ = h.run(t, ExitError, "--json", "account", "edit", "github", "--name", "work")
	for _, want := range []string{`still has the name \"github\"`, `\"work\" may exist beside it`, "the disk is full"} {
		if !strings.Contains(out, want) {
			t.Errorf("error = %s, want %q", out, want)
		}
	}

	store.put, store.delete = false, true
	out, _ = h.run(t, ExitError, "--json", "account", "edit", "github", "--name", "work")
	for _, want := range []string{
		acrederr.StoreDenied, `saved as both \"github\" and \"work\"`, `remove \"github\" from the same store`, "the keyring is locked",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("error = %s, want %q", out, want)
		}
	}
	after := whole(t, h.store, "work")
	if !reflect.DeepEqual(whole(t, h.store, "github"), before) || after.Password != testPassword || after.TOTP == nil {
		t.Fatalf("an account was lost: %v", after)
	}
}

// reserve takes the next step of name, without waiting for it.
func reserve(t *testing.T, queue *totp.Queue, name string) int64 {
	t.Helper()
	r, err := queue.Reserve(name, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return r.Step
}

func TestRenameGivesNoCodeAgain(t *testing.T) {
	h := newHarness(t)
	h.add(t, "github", "https://example.com", testSeed)
	const now = 3_000_000 / 30
	h.run(t, ExitOK, "fill", "github", "--only", "totp")
	h.run(t, ExitOK, "account", "edit", "github", "--name", "work")
	if step := reserve(t, h.deps.Queue, "work"); step != now+1 {
		t.Fatalf("step under the new name = %d, want the one after %d", step, now)
	}
	// And back, to a name whose steps were held only for the rename.
	h.run(t, ExitOK, "account", "edit", "work", "--name", "github")
	h.deps.Queue.Now = func() time.Time { return time.Unix(3_000_030, 0) }
	if step := reserve(t, h.deps.Queue, "github"); step != now+2 {
		t.Fatalf("step after renaming back = %d, want %d", step, now+2)
	}
}

func TestRenameFromTheExtension(t *testing.T) {
	h := newHarness(t)
	h.add(t, "github", "https://example.com", testSeed)
	accounts := &vault.Service{Store: h.store}
	shown, err := accounts.Lookup(t.Context(), "github")
	if err != nil {
		t.Fatal(err)
	}
	confirmer := &answers{}
	h.deps.Confirmer = confirmer
	deps := h.deps
	ops := operations{deps, deps.extensionGrant(saveConfirm)}
	refused := func(err error) {
		t.Helper()
		if !acrederr.IsCode(err, acrederr.NotPermitted) {
			t.Fatalf("error = %v", err)
		}
		if records, _ := h.store.List(t.Context()); len(records) != 1 || records[0].Alias != "github" {
			t.Fatalf("accounts = %v", records)
		}
	}

	_, err = ops.rename(t.Context(), "github", "work", shown.SavedAt)
	refused(err)
	text, err := confirmer.asked[0].Text()
	if err != nil || text != `rename the account "github" to "work"` {
		t.Fatalf("asked %q, %v", text, err)
	}

	// Saved again while the person was asked.
	confirmer.yes = true
	confirmer.during = func() {
		if _, err := accounts.SetAgents(t.Context(), shown, vault.AgentsDeny); err != nil {
			t.Error(err)
		}
	}
	_, err = ops.rename(t.Context(), "github", "work", shown.SavedAt)
	if err == nil || !strings.Contains(err.Error(), "replaced") {
		t.Fatalf("error = %v", err)
	}
	// And since it was shown, which asks nothing.
	_, err = ops.rename(t.Context(), "github", "work", shown.SavedAt)
	refused(err)
	if len(confirmer.asked) != 2 {
		t.Fatalf("asked %d times", len(confirmer.asked))
	}

	for _, g := range []grant{mcpGrant(savePolicy{unrestricted: true, overwrite: true}), deps.extensionGrant(saveDeny)} {
		_, err = operations{deps, g}.rename(t.Context(), "github", "work", shown.SavedAt)
		refused(err)
	}

	confirmer.during = nil
	now, err := accounts.Lookup(t.Context(), "github")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ops.rename(t.Context(), "github", "work", now.SavedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.Lookup(t.Context(), "github"); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("the old name: %v", err)
	}
	if got := confirmer.asked[2].Operation; got != confirm.Rename {
		t.Fatalf("operation = %q", got)
	}
}

// writeTestKey writes a key for a file store under dir and returns its path.
func writeTestKey(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "key")
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if err := os.WriteFile(path, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// meanwhile is a prompter or browser during whose use something else happens.
type meanwhile struct {
	*fakePrompter
	*fakeBrowser
	do func()
}

func (m *meanwhile) once() {
	if do := m.do; do != nil {
		m.do = nil
		do()
	}
}

func (m *meanwhile) Secret(ctx context.Context, prompt string) (string, error) {
	m.once()
	return m.fakePrompter.Secret(ctx, prompt)
}

func (m *meanwhile) Open(context.Context, string) (fill.Realm, error) { return m, nil }

func (m *meanwhile) Call(ctx context.Context, op string, arg any) (json.RawMessage, error) {
	if op == "check" {
		m.once()
	}
	return m.fakeBrowser.Call(ctx, op, arg)
}

func (m *meanwhile) Close() error { return nil }

// The secret of a fill with a password too is read before its turn is taken.
func TestRenameDuringAFill(t *testing.T) {
	h := newHarness(t)
	h.add(t, "github", "https://example.com", testSeed)
	browser := &meanwhile{fakeBrowser: h.browser, do: func() {
		h.run(t, ExitOK, "account", "edit", "github", "--name", "work")
	}}
	h.deps.OpenBrowser = func(context.Context, Binding) (Browser, error) { return browser, nil }
	out, _ := h.run(t, ExitError, "--json", "fill", "github", "--only", "password,totp")
	if !strings.Contains(out, acrederr.UnknownAccount) {
		t.Fatalf("fill = %s", out)
	}
	for _, sent := range h.browser.sent {
		if strings.HasPrefix(sent, `["fill"`) {
			t.Fatal("the fill went on")
		}
	}
}

func TestRenameOntoANameBeingAdded(t *testing.T) {
	h := newHarness(t)
	h.add(t, "github", "https://example.com", testSeed)
	before := whole(t, h.store, "github")
	h.prompt.answers = []string{"bob", "another-password", ""}
	h.deps.Prompter = &meanwhile{fakePrompter: h.prompt, do: func() {
		other := h.deps
		other.Prompter = &fakePrompter{}
		var out, errOut bytes.Buffer
		if code := RunWithDeps(t.Context(), []string{"acred", "account", "edit", "github", "--name", "work"},
			BuildInfo{}, other, &out, &errOut); code != ExitOK {
			t.Errorf("rename: %s", errOut.String())
		}
	}}
	h.run(t, ExitError, "account", "add", "work", "--site", "https://bank.example")
	after := whole(t, h.store, "work")
	if after.Password != before.Password || !reflect.DeepEqual(after.Origins, before.Origins) {
		t.Fatalf("the renamed account was overwritten: %v", after)
	}
}
