package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/tui"
	"github.com/brettinternet/acred/internal/vault"
)

// oneOfEach saves the accounts that the export of oneOfEachExport is compared
// with, and writes it: a login that is new, different, here, and skipped.
func oneOfEach(t *testing.T, h *harness) string {
	t.Helper()
	accounts := &vault.Service{Store: h.store}
	for _, name := range []string{"here", "changed"} {
		if err := accounts.Save(t.Context(), vault.Account{
			Alias: name, Origins: []string{"https://" + name + ".example"}, Username: "ann",
			Password: testPassword, Agents: vault.AgentsAllow, CreatedVia: vault.CreatedViaCLI,
		}, false); err != nil {
			t.Fatal(err)
		}
	}
	return exportFile(t, "name,url,username,password\n"+
		"here,https://here.example,ann,"+testPassword+"\n"+
		"changed,https://changed.example,ann,Second-pass\n"+
		"fresh,https://fresh.example,ann,Fresh-pass-1\n"+
		"nosite,,ann,Lost-pass-2\n")
}

// recordedBulk is the record's imports, backups, and restores.
func recordedBulk(t *testing.T, h *harness) []string {
	t.Helper()
	entries, err := h.deps.Activity.Entries()
	if err != nil {
		t.Fatal(err)
	}
	var bulk []string
	for _, e := range entries {
		if e.Operation == "import" || e.Operation == "backup" || e.Operation == "restore" {
			bulk = append(bulk, fmt.Sprintf("%s %s %d %s", e.Client, e.Operation, e.Accounts, e.Result))
		}
	}
	return bulk
}

// What the keys of the terminal UI write, from the list to the store.
func TestTUIImportWritesOnlyWhatIsTaken(t *testing.T) {
	h := newHarness(t)
	h.deps.Activity = &activity.Log{Path: filepath.Join(t.TempDir(), "activity.jsonl")}
	t.Chdir(t.TempDir())
	path := oneOfEach(t, h)
	h.deps.ProbeBrowser = func(context.Context, Binding) (ProbedBrowser, error) { return fakeProbed{}, nil }
	h.deps.IsTerminal = func(io.Writer) bool { return true }
	before := snapshot(t, h.store)

	input, keys := io.Pipe()
	defer keys.Close()
	h.deps.Stdin = input
	drawn := &drawing{}
	done := make(chan int, 1)
	go func() {
		done <- RunWithDeps(t.Context(), []string{"acred", "tui"}, BuildInfo{}, h.deps, drawn, io.Discard)
	}()
	await := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("no %s", what)
			}
		}
	}
	// Each key is its own read, as a person types them.
	send := func(typed ...string) {
		t.Helper()
		for _, key := range typed {
			if _, err := keys.Write([]byte(key)); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	open := func() {
		t.Helper()
		drawn.mu.Lock()
		drawn.drawn.Reset()
		drawn.mu.Unlock()
		send("i", path, "\r")
		await("list", func() bool { return drawn.contains("already") })
	}
	await("accounts", func() bool { return drawn.contains("changed") })

	open()
	await("which values differ", func() bool { return drawn.contains("differs: password") })
	send("\x1b")
	// The view is gone, so ctrl+s asks nothing: y opens the selected account,
	// which esc closes.
	send("\x13", "y", "\x1b")
	if !reflect.DeepEqual(snapshot(t, h.store), before) {
		t.Fatal("esc before ctrl+s wrote")
	}

	open()
	send("\x13", "y")
	await("new account", func() bool { return len(snapshot(t, h.store)) == 3 })
	if h.password(t, "changed") != testPassword {
		t.Fatal("a different account was changed without being taken")
	}
	account, err := (&vault.Service{Store: h.store}).Lookup(t.Context(), "fresh")
	if err != nil || account.Agents != vault.AgentsDeny {
		t.Fatalf("imported account: %v, agents %q", err, account.Agents)
	}

	// One entry for the import, and none for the list that was left.
	if got := recordedBulk(t, h); !slices.Equal(got, []string{"tui import 1 ok"}) {
		t.Fatalf("record: %q", got)
	}

	// The different one is listed first.
	open()
	send(" ", "\x13", "y")
	await("changed account", func() bool { return h.password(t, "changed") == "Second-pass" })
	send("q")
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("acred did not end")
	}
	for _, value := range []string{testPassword, "Second-pass", "Fresh-pass-1", "Lost-pass-2"} {
		if drawn.contains(value) {
			t.Errorf("drawn: %q", value)
		}
	}
}

// stoppingStore ends a context at the first write, as esc during a write does.
type stoppingStore struct {
	vault.Store
	stop context.CancelFunc
}

func (s stoppingStore) Put(ctx context.Context, alias string, meta, sec []byte) error {
	s.stop()
	return s.Store.Put(ctx, alias, meta, sec)
}

// b writes what acred restore reads, and the view's restore writes what was
// taken, with the approvals of the command.
func TestTUIBackupAndRestore(t *testing.T) {
	h, confirmer := backupHarness(t)
	h.deps.Activity = &activity.Log{Path: filepath.Join(t.TempDir(), "activity.jsonl")}
	everyKind(t, h.store)
	client := tuiClient{deps: h.deps, reveals: revealConfirm}
	path := filepath.Join(t.TempDir(), "accounts.acred")

	confirmer.yes = false
	if _, err := client.NewBackup(t.Context(), path); err == nil {
		t.Fatal("a backup without approval")
	}
	confirmer.yes, confirmer.asked = true, nil
	left, err := client.NewBackup(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	left.Abandon()
	confirmer.asked = nil
	target, err := client.NewBackup(t.Context(), path)
	if err != nil || len(confirmer.asked) != 1 || confirmer.asked[0].Operation != confirm.Backup {
		t.Fatalf("approval: %v, %+v", err, confirmer.asked)
	}
	if line, err := target.Write(t.Context(), testPassphrase); err != nil || !strings.HasPrefix(line, "Backed up 2 accounts") {
		t.Fatalf("write: %q, %v", line, err)
	}
	h.prompt.answers = []string{testPassphrase}
	if out, _ := h.run(t, ExitOK, "restore", path); !strings.Contains(out, "no account was changed") {
		t.Fatalf("restore of the backup: %s", out)
	}

	all := snapshot(t, h.store)
	accounts := &vault.Service{Store: h.store}
	summary, err := accounts.Lookup(t.Context(), "bank")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.Edit(t.Context(), summary, vault.Edit{
		Account: vault.Account{Alias: "bank", Origins: summary.Origins, Password: "Changed-since-backup", CreatedVia: vault.CreatedViaCLI}, // gitleaks:allow (test fixture)
		Keep:    []string{"username", "totp", "company", "pin"}, AllowHTTP: true,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.store.Delete(t.Context(), "tool"); err != nil {
		t.Fatal(err)
	}
	changed := snapshot(t, h.store)

	open := func() (tui.File, tui.Entries) {
		t.Helper()
		file, err := client.OpenFile(t.Context(), path)
		if err != nil || !file.Backup() {
			t.Fatalf("open: %v", err)
		}
		var wrong *tui.PassphraseError
		if _, err := file.Entries(t.Context(), "not the passphrase"); !errors.As(err, &wrong) {
			t.Fatalf("wrong passphrase: %v", err)
		}
		entries, err := file.Entries(t.Context(), testPassphrase)
		if err != nil {
			t.Fatal(err)
		}
		return file, entries
	}
	file, entries := open()
	text := fmt.Sprintf("%+v", entries)
	for _, value := range []string{testPassword, "Changed-since-backup", testSeed, "4321-secret", "from-command", testPassphrase} {
		if strings.Contains(text, value) {
			t.Errorf("an entry holds %q", value)
		}
	}
	bank, tool := entries.Entries[0], entries.Entries[1]
	if bank.State != tui.StateDifferent || !strings.Contains(strings.Join(bank.Notes, "\n"), "differs: password") ||
		tool.State != tui.StateNew || !tool.Commands {
		t.Fatalf("entries: %+v", entries.Entries)
	}

	// Taking the command alone leaves the different one, and asks about the command.
	confirmer.asked = nil
	if line, err := file.Write(t.Context(), []int{1}, "", nil); err != nil || line != "Restored 1 account" {
		t.Fatalf("restore: %q, %v", line, err)
	}
	if len(confirmer.asked) != 1 || !confirmer.asked[0].Command || h.password(t, "bank") != "Changed-since-backup" {
		t.Fatalf("asked %+v", confirmer.asked)
	}
	if got := snapshot(t, h.store); got["tool"] != all["tool"] {
		t.Fatal("the restored account is not as it was backed up")
	}

	// One that changed after the list was made is left alone.
	file, _ = open()
	if err := h.store.Put(t.Context(), "bank", []byte(strings.Replace(changed["bank"][0], `"saved_at":"2`, `"saved_at":"1`, 1)),
		[]byte(changed["bank"][1])); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(t.Context(), []int{0}, "", nil); err == nil || !strings.Contains(err.Error(), "changed after it was listed") {
		t.Fatalf("restore of a changed account: %v", err)
	}
	if h.password(t, "bank") != "Changed-since-backup" {
		t.Fatal("a changed account was replaced")
	}

	// Newest first: the refused and the changed restore, the restore, the wrong
	// passphrases, and the backups. The command's restore of the same accounts
	// wrote nothing, and so has no entry.
	record := recordedBulk(t, h)
	for _, want := range []string{"tui backup 0 not_permitted", "tui backup 0 cancelled", "tui backup 2 ok",
		"tui restore 1 ok", "tui restore 0 error"} {
		if !slices.Contains(record, want) {
			t.Errorf("no %q in %q", want, record)
		}
	}

	// A stop lands between two accounts.
	for name := range all {
		if err := h.store.Delete(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	client.deps.OpenStore = func(vault.Options) (vault.Store, error) { return stoppingStore{h.store, stop}, nil }
	file, err = client.OpenFile(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Entries(t.Context(), testPassphrase); err != nil {
		t.Fatal(err)
	}
	if line, err := file.Write(ctx, []int{0, 1}, "", nil); err != nil || line != "Stopped · Restored 1 account" {
		t.Fatalf("stopped restore: %q, %v", line, err)
	}
	if left := snapshot(t, h.store); len(left) != 1 {
		t.Fatalf("wrote %d accounts", len(left))
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

// lockingStore refuses every write after the first, as a keyring that locks.
type lockingStore struct {
	vault.Store
	puts *int
}

func (s lockingStore) Put(ctx context.Context, alias string, meta, sec []byte) error {
	if *s.puts++; *s.puts > 1 {
		return &acrederr.Error{Code: acrederr.StoreDenied, Message: "the store is locked"}
	}
	return s.Store.Put(ctx, alias, meta, sec)
}

// An import that a store stops says what was saved, and that the file is still
// there to delete.
func TestTUIImportSaysWhatAFailedImportSaved(t *testing.T) {
	h := newHarness(t)
	path := exportFile(t, "name,url,username,password\n"+
		"one,https://one.example,ann,Made-up-1\ntwo,https://two.example,ann,Made-up-2\n")
	puts := 0
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return lockingStore{h.store, &puts}, nil }
	file, err := tuiClient{deps: h.deps}.OpenFile(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Entries(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	_, err = file.Write(t.Context(), []int{0, 1}, vault.AgentsDeny, nil)
	if !acrederr.IsCode(err, acrederr.StoreDenied) || !strings.Contains(err.Error(), "Added 1,") ||
		!strings.Contains(err.Error(), "still holds every password") {
		t.Fatalf("write: %v", err)
	}
}
