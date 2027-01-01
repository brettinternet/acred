package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/backup"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/passkey"
	"github.com/brettinternet/acred/internal/vault"
)

const testPassphrase = "correct horse battery" // gitleaks:allow (test fixture)

// backupHarness is a harness at a terminal, with a person who approves.
func backupHarness(t *testing.T) (*harness, *answers) {
	t.Helper()
	h := newHarness(t)
	t.Setenv("ACRED_TUI_REVEAL", "")
	confirmer := &answers{yes: true}
	h.deps.Confirmer = confirmer
	h.deps.IsTerminal = func(io.Writer) bool { return true }
	return h, confirmer
}

// testKey is a passkey's private key of ML-DSA-44.
func testKey(t *testing.T) []byte {
	t.Helper()
	made, err := passkey.Register("bank.example", passkey.MLDSA44, false)
	if err != nil {
		t.Fatal(err)
	}
	return made.PrivateKey
}

// everyKind saves accounts holding every kind of value between them.
func everyKind(t *testing.T, store vault.Store) []string {
	t.Helper()
	h := &vault.Service{Store: store}
	seed, err := parseSeed(testSeed)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []vault.Account{
		{
			Alias: "bank", Origins: []string{"https://bank.example", "http://intranet.example"},
			Username: "ann@example.com", Password: testPassword, TOTP: seed, Agents: vault.AgentsDeny,
			Values:       map[string]string{"company": "initech"},
			SecretValues: map[string]string{"pin": "4321-secret"}, // gitleaks:allow (test fixture)
			CreatedVia:   vault.CreatedViaCLI,
		},
		{
			Alias: "tool", Origins: []string{"https://tool.example"}, UsernameCommand: "echo user-from-command",
			PasswordCommand: "echo from-command", TOTPCommand: "echo 123456", CreatedVia: vault.CreatedViaCLI,
		},
	} {
		if err := h.Save(t.Context(), a, true); err != nil {
			t.Fatal(err)
		}
	}
	summary, err := h.Lookup(t.Context(), "bank")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.SetPasskey(t.Context(), summary, &vault.Passkey{
		RPID: "bank.example", CredentialID: []byte{1}, Algorithm: -48, BackupEligible: true,
		UserHandle: []byte{2}, PrivateKey: testKey(t),
	}); err != nil {
		t.Fatal(err)
	}
	return []string{"bank", "tool"}
}

func snapshot(t *testing.T, store vault.Store) map[string][2]string {
	t.Helper()
	records, err := store.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	items := map[string][2]string{}
	for _, r := range records {
		meta, sec, err := store.Get(t.Context(), r.Alias)
		if err != nil {
			t.Fatal(err)
		}
		items[r.Alias] = [2]string{string(meta), string(sec)}
	}
	return items
}

func (h *harness) backUp(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "accounts.acred")
	h.prompt.answers = []string{testPassphrase, testPassphrase}
	h.run(t, ExitOK, "backup", path)
	return path
}

func TestBackupRestoresEveryValueIntoAnotherStore(t *testing.T) {
	h, confirmer := backupHarness(t)
	names := everyKind(t, h.store)
	path := h.backUp(t)
	if want := (confirm.Change{Operation: confirm.Backup, Accounts: 2}); len(confirmer.asked) != 1 ||
		!reflect.DeepEqual(confirmer.asked[0], want) {
		t.Fatalf("asked %+v", confirmer.asked)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, clear := range []string{"bank", "tool", "example", "ann@", testPassword, testSeed, "initech", "echo"} {
		if bytes.Contains(data, []byte(clear)) {
			t.Errorf("the file holds %q in the clear", clear)
		}
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode() != fs.FileMode(0o600) || info.Size() != 64<<10+84 {
		t.Fatalf("file = %v, %v", info.Mode(), info.Size())
	}
	if left, err := os.ReadDir(filepath.Dir(path)); err != nil || len(left) != 1 {
		t.Fatalf("left beside the backup: %v, %v", left, err)
	}

	// A file that is there is not replaced.
	h.prompt.answers = []string{testPassphrase, testPassphrase}
	h.run(t, ExitError, "backup", path)
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, data) {
		t.Fatal("the file changed")
	}

	before := snapshot(t, h.store)
	other := stores["file"](t, h)
	h.prompt.answers = []string{testPassphrase, "y"}
	out, _ := h.run(t, ExitOK, "restore", path)
	if !strings.Contains(out, "runs commands") || !strings.Contains(out, "Restored 2 accounts") {
		t.Errorf("output = %q", out)
	}
	if after := snapshot(t, other); !reflect.DeepEqual(before, after) {
		t.Fatalf("restored accounts differ: %d, then %d", len(before), len(after))
	}
	for _, name := range names {
		whole(t, other, name)
	}

	// The same again changes and asks nothing.
	h.prompt.answers = []string{testPassphrase}
	out, _ = h.run(t, ExitOK, "restore", path)
	if !strings.Contains(out, "Nothing to restore") {
		t.Errorf("output = %q", out)
	}
}

func TestRestoreRefusesADamagedFile(t *testing.T) {
	h, _ := backupHarness(t)
	everyKind(t, h.store)
	path := h.backUp(t)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	other := &vault.MemoryStore{}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return other, nil }
	refused := func(what string, data []byte, passphrase, want string) {
		t.Helper()
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		h.prompt.answers = []string{passphrase, "y"}
		_, errOut := h.run(t, ExitError, "restore", path)
		if !strings.Contains(errOut, want) {
			t.Errorf("%s: %q", what, errOut)
		}
		if len(snapshot(t, other)) != 0 {
			t.Fatalf("%s: the store was written", what)
		}
	}
	const open = "the passphrase is wrong, or the file is damaged"
	changed := func(at int) []byte {
		data := slices.Clone(good)
		data[at] ^= 1
		return data
	}
	refused("wrong passphrase", good, "correct horse batterz", open)
	// One byte in each part: passes, memory, lanes, salt, nonce, ciphertext, tag.
	for _, at := range []int{18, 22, 23, 24, 56, 68, len(good) - 1} {
		refused("changed byte", changed(at), testPassphrase, open)
	}
	refused("cut short", good[:len(good)-1], testPassphrase, open)
	refused("cut to its header", good[:56], testPassphrase, open)
	refused("longer", append(slices.Clone(good), 0), testPassphrase, open)
	// Were this memory taken, the test would not survive it.
	greedy := slices.Clone(good)
	binary.BigEndian.PutUint32(greedy[19:], 1<<32-1)
	refused("absurd memory", greedy, testPassphrase, open)
	refused("changed magic", changed(0), testPassphrase, "not a backup that acred made")
	refused("another manager's export", []byte("url,username,password\n"), testPassphrase, "not a backup that acred made")
	newer := slices.Clone(good)
	newer[13] = '2'
	refused("newer format", newer, testPassphrase, "update acred")
}

// A restore replaces nothing without asking for that account, and what lets
// agents do more takes the approval that it takes elsewhere.
func TestRestoreAsksBeforeItReplaces(t *testing.T) {
	h, confirmer := backupHarness(t)
	h.add(t, "github", "https://example.com", testSeed)
	h.add(t, "work", "https://bank.example", "")
	path := h.backUp(t)
	accounts := &vault.Service{Store: h.store}
	for _, name := range []string{"github", "work"} {
		summary, err := accounts.Lookup(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := accounts.SetAgents(t.Context(), summary, vault.AgentsDeny); err != nil {
			t.Fatal(err)
		}
	}
	before := snapshot(t, h.store)
	unchanged := func() {
		t.Helper()
		if !reflect.DeepEqual(before, snapshot(t, h.store)) {
			t.Fatal("an account changed")
		}
	}

	// Enter keeps the one that is here.
	h.prompt.answers = []string{testPassphrase, "", ""}
	out, _ := h.run(t, ExitOK, "restore", path)
	if !strings.Contains(out, "lets agents do more: allow, here deny") {
		t.Errorf("output = %q", out)
	}
	unchanged()

	// Without the approval, nothing at all is restored, the one agreed to before
	// it included.
	confirmer.yes = false
	h.prompt.answers = []string{testPassphrase, "y", "y"}
	h.run(t, ExitError, "restore", path)
	unchanged()

	// An account that changes while the person is asked stops the whole restore.
	confirmer.yes = true
	h.deps.Confirmer = confirmerFunc(func(ctx context.Context, _ confirm.Change) error {
		summary, err := accounts.Lookup(ctx, "work")
		if err != nil {
			return err
		}
		_, err = accounts.SetAgents(ctx, summary, vault.AgentsConfirm)
		return err
	})
	h.prompt.answers = []string{testPassphrase, "y", "n"}
	h.run(t, ExitOK, "restore", path) // work is kept, so its change stops nothing
	if got := whole(t, h.store, "github").Agents; got != vault.AgentsAllow {
		t.Fatalf("github is %s for agents", got)
	}
	before = snapshot(t, h.store)
	h.prompt.answers = []string{testPassphrase, "y"} // only work differs now
	_, errOut := h.run(t, ExitError, "restore", path)
	if !strings.Contains(errOut, "changed after it was listed") {
		t.Errorf("stderr = %q", errOut)
	}
}

type confirmerFunc func(context.Context, confirm.Change) error

func (f confirmerFunc) Confirm(ctx context.Context, change confirm.Change) error {
	return f(ctx, change)
}

func TestBackupRefused(t *testing.T) {
	h, confirmer := backupHarness(t)
	h.add(t, "github", "https://example.com", testSeed)
	path := filepath.Join(t.TempDir(), "accounts.acred")
	none := func(what string, want int) string {
		t.Helper()
		h.prompt.answers = []string{testPassphrase, testPassphrase}
		_, errOut := h.run(t, want, "backup", path)
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("%s: a file was written", what)
		}
		return errOut
	}
	confirmer.yes = false
	none("declined", ExitError)

	asked := len(confirmer.asked)
	t.Setenv("ACRED_TUI_REVEAL", "deny")
	if errOut := none("deny", ExitError); !strings.Contains(errOut, "tui.reveal") {
		t.Errorf("stderr = %q", errOut)
	}
	t.Setenv("ACRED_TUI_REVEAL", "")
	t.Setenv("SSH_CONNECTION", "192.0.2.1 1 192.0.2.2 22")
	if errOut := none("over SSH", ExitError); !strings.Contains(errOut, "tui.reveal") {
		t.Errorf("stderr = %q", errOut)
	}
	t.Setenv("SSH_CONNECTION", "")
	if len(confirmer.asked) != asked {
		t.Error("asked where the setting or the session refuses")
	}

	confirmer.yes = true
	h.prompt.noTerminal = true
	none("no terminal", ExitUsage)
	h.prompt.noTerminal = false
	h.run(t, ExitUsage, "--json", "backup", path)
	h.run(t, ExitUsage, "--json", "restore", path)

	// An account that cannot be read leaves no file, which would look complete.
	if err := h.store.Put(t.Context(), "newer", []byte(`{"from_a_later_build":1}`), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if errOut := none("unreadable account", ExitError); !strings.Contains(errOut, "newer") ||
		!strings.Contains(errOut, "no backup was written") {
		t.Errorf("stderr = %q", errOut)
	}

	// A setting for agents of a later build reads as deny, and would be written
	// back by a restore as what it is not here.
	meta, sec, err := h.store.Get(t.Context(), "github")
	if err != nil {
		t.Fatal(err)
	}
	meta = append(bytes.TrimSuffix(meta, []byte("}")), `,"agents":"once-a-day"}`...)
	if err := errors.Join(h.store.Delete(t.Context(), "newer"), h.store.Put(t.Context(), "github", meta, sec)); err != nil {
		t.Fatal(err)
	}
	none("unknown setting for agents", ExitError)
}

// fullStore takes room more writes.
type fullStore struct {
	*vault.MemoryStore
	room  *int
	cause error
}

func (s fullStore) Put(ctx context.Context, alias string, metadata, secret []byte) error {
	if *s.room == 0 {
		return &acrederr.Error{Code: acrederr.StoreUnavailable, Message: "the store is full", Err: s.cause}
	}
	*s.room--
	return s.MemoryStore.Put(ctx, alias, metadata, secret)
}

// A restore that stops at a save which was written, or may have been, does not
// say that nothing was restored.
func TestRestoreStoppedAtAWrittenSave(t *testing.T) {
	for _, cause := range []error{vault.ErrSaved, vault.ErrUnsettled} {
		h, _ := backupHarness(t)
		everyKind(t, h.store)
		path := h.backUp(t)
		room := 0
		other := fullStore{MemoryStore: &vault.MemoryStore{}, room: &room, cause: cause}
		h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return other, nil }
		h.prompt.answers = []string{testPassphrase, "y"}
		_, errOut := h.run(t, ExitError, "restore", path)
		if strings.Contains(errOut, "nothing was") || !strings.Contains(errOut, "run it again") ||
			!strings.Contains(errOut, `account "bank": the store is full`) {
			t.Errorf("%v: stderr = %q", cause, errOut)
		}
	}
}

// A store that fails partway leaves accounts written, which the person is told.
func TestRestoreSaysWhatItWroteBeforeAFailure(t *testing.T) {
	h, _ := backupHarness(t)
	everyKind(t, h.store)
	path := h.backUp(t)
	room := 1
	other := fullStore{MemoryStore: &vault.MemoryStore{}, room: &room}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return other, nil }
	h.prompt.answers = []string{testPassphrase, "y"}
	_, errOut := h.run(t, ExitError, "restore", path)
	for _, want := range []string{`restored only "bank"`, `account "tool": the store is full`, "(store_unavailable)"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr = %q, want %q", errOut, want)
		}
	}
}

// A backup asks of an account what reading it does, not what saving it does:
// the public suffix list grows, and an account saved before a save refused
// something of it must not make a backup unrestorable.
func TestBackupKeepsWhatASaveWouldNowRefuse(t *testing.T) {
	h, _ := backupHarness(t)
	const name = "wild"
	meta := `{"origins":["https://*.github.io"],"fields":["password"],"created_via":"cli","saved_at":"2026-01-02T03:04:05Z"}`
	if err := h.store.Put(t.Context(), name, []byte(meta), []byte(`{"password":"pass\tword"}`)); err != nil { // gitleaks:allow (test fixture)
		t.Fatal(err)
	}
	path := h.backUp(t)
	before := snapshot(t, h.store)

	other := &vault.MemoryStore{}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return other, nil }
	h.prompt.answers = []string{testPassphrase, "y"}
	h.run(t, ExitOK, "restore", path)
	if after := snapshot(t, other); !reflect.DeepEqual(after, before) {
		t.Fatalf("restored %d accounts", len(after))
	}
}

// bashArgs is the arguments of a printed acred command, as bash reads it.
func bashArgs(t *testing.T, command string) []string {
	t.Helper()
	words, err := exec.CommandContext(t.Context(), "bash", "-c", `printf '%s\0' `+command).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(words), "\x00"), "\x00")[1:]
}

// An account under a name that a save no longer takes is used and renamed, by
// the command that a backup prints for it; no backup or restore takes the name.
func TestNameThatASaveRefuses(t *testing.T) {
	long := strings.Repeat("l", 65)
	for _, name := range []string{"-work", "zero\u200bwidth", "caf\u00e9", long} {
		h, _ := backupHarness(t)
		meta := `{"origins":["https://example.com"],"fields":["password"],"created_via":"cli","saved_at":"2026-01-02T03:04:05Z"}`
		secret := `{"password":"<password>"}`
		if err := h.store.Put(t.Context(), name, []byte(meta), []byte(secret)); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"account", "add", name}, {"account", "add", "--", name}} {
			if _, errOut := h.run(t, ExitUsage, args...); !strings.Contains(errOut, vault.NameRule) {
				t.Errorf("%q: stderr = %q, want the rule", args, errOut)
			}
		}
		h.run(t, ExitOK, "account", "edit", "--agents", "deny", "--", name)

		_, errOut := h.run(t, ExitError, "backup", filepath.Join(t.TempDir(), "accounts.acred"))
		want := vault.AccountCommand("acred account edit", name, " --name <new name>")
		if !strings.Contains(errOut, vault.NameRule) || !strings.Contains(errOut, want) {
			t.Fatalf("%q: stderr = %q, want %q", name, errOut, want)
		}
		data, err := backup.Seal([]vault.Item{{Alias: name, Metadata: []byte(meta), Secret: []byte(secret)}}, testPassphrase)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "old.acred")
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		h.prompt.answers = []string{testPassphrase, "y"}
		if _, errOut := h.run(t, ExitError, "restore", file); !strings.Contains(errOut, vault.NameRule) {
			t.Errorf("%q: stderr = %q, want the rule", name, errOut)
		}

		h.run(t, ExitOK, bashArgs(t, strings.Replace(want, "<new name>", "renamed", 1))...)
		h.backUp(t)
	}
}

// seedOnlyKey is an ML-DSA-44 private key in PKCS #8 with its seed alone.
const seedOnlyKey = "MDQCAQAwCwYJYIZIAWUDBAMRBCKAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f" // gitleaks:allow (test fixture)

// der is a DER value with the tag.
func der(tag byte, content []byte) []byte {
	switch n := len(content); {
	case n < 128:
		return append([]byte{tag, byte(n)}, content...)
	case n < 256:
		return append([]byte{tag, 0x81, byte(n)}, content...)
	default:
		return append([]byte{tag, 0x82, byte(n >> 8), byte(n)}, content...)
	}
}

// The documents of docs/design.md, Items, written by hand: what another writer
// has to make. A name with a "/" would be another item of the store.
func TestRestoreTakesDocumentsAsDocumented(t *testing.T) {
	h, _ := backupHarness(t)
	items := []vault.Item{
		{
			Alias: "all",
			Metadata: []byte(`{
				"origins": ["https://example.com"],
				"fields": ["username", "password", "totp", "passkey"],
				"username": "ann",
				"values": {"company": "initech"},
				"secret_fields": ["pin"],
				"totp": {"digits": 8, "period_seconds": 60},
				"passkey": {"rp_id": "example.com", "credential_id": "AQ==", "algorithm": -48, "backup_eligible": true},
				"created_via": "cli",
				"saved_at": "2026-12-31T12:00:00.5Z",
				"agents": "deny",
				"match": {"https://example.com": "host"}
			}`),
			Secret: []byte(`{
				"password": "<password>",
				"totp": {"seed": "SGVsbG8h3q2+7w==", "algorithm": "SHA256"},
				"passkey": {"user_handle": "Ag==", "private_key": "` + seedOnlyKey + `"},
				"secret_values": {"pin": "1234"}
			}`),
		},
		{
			Alias: "commands",
			Metadata: []byte(`{
				"origins": ["https://example.com"],
				"fields": ["username", "password", "totp"],
				"username_from_command": true,
				"totp": {"digits": 6, "period_seconds": 30},
				"created_via": "cli",
				"saved_at": "2026-12-31T12:00:00Z",
				"match": {"https://example.com": "a-later-choice"}
			}`),
			Secret: []byte(`{"username_command": "echo a", "password_command": "echo b", "totp_command": "echo 123456"}`),
		},
	}
	restore := func(want int, items []vault.Item) {
		t.Helper()
		data, err := backup.Seal(items, testPassphrase)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "by-hand.acred")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		h.prompt.answers = []string{testPassphrase, "y"}
		h.run(t, want, "restore", path)
	}
	other := items[1]
	other.Alias = "token/all"
	restore(ExitError, []vault.Item{items[0], other})
	// A code command without the digits and period that a fill takes.
	broken := items[1]
	broken.Metadata = bytes.Replace(broken.Metadata, []byte(`"totp": {"digits": 6, "period_seconds": 30},`), nil, 1)
	restore(ExitError, []vault.Item{broken})
	if len(snapshot(t, h.store)) != 0 {
		t.Fatal("wrote from a file it refused")
	}
	// A passkey that no sign-in could use: ML-DSA with the expanded key, alone
	// or beside the seed (RFC 9881's other two forms), or of another algorithm.
	ml44 := []byte{0x30, 0x0b, 0x06, 0x09, 0x60, 0x86, 0x48, 0x01, 0x65, 0x03, 0x04, 0x03, 0x11}
	pkcs8 := func(inner []byte) string {
		body := append(append([]byte{2, 1, 0}, ml44...), der(0x04, inner)...)
		return base64.StdEncoding.EncodeToString(der(0x30, body))
	}
	expanded := der(0x04, make([]byte, 2560))
	for _, private := range []string{
		pkcs8(der(0x30, append(der(0x04, make([]byte, 32)), expanded...))),
		pkcs8(expanded),
	} {
		unusable := items[0]
		unusable.Secret = bytes.Replace(unusable.Secret, []byte(seedOnlyKey), []byte(private), 1)
		restore(ExitError, []vault.Item{unusable, items[1]})
	}
	another := items[0]
	another.Metadata = bytes.Replace(another.Metadata, []byte(`"algorithm": -48`), []byte(`"algorithm": -49`), 1)
	restore(ExitError, []vault.Item{another, items[1]})
	if len(snapshot(t, h.store)) != 0 {
		t.Fatal("wrote a passkey that cannot sign")
	}

	restore(ExitOK, items)
	if got := snapshot(t, h.store); len(got) != 2 {
		t.Fatalf("restored %d accounts", len(got))
	}
	summary, err := (&vault.Service{Store: h.store}).Lookup(t.Context(), "commands")
	if err != nil || summary.Choice("https://example.com") != vault.MatchHost {
		t.Fatalf("choice = %v, %v", summary.Match, err)
	}
}

// A restore asks before it lets agents use a whole website, and writes the
// choice of the file, not a wider one of the account it replaces.
func TestRestoreAsksBeforeAgentsGetAWholeWebsite(t *testing.T) {
	h, confirmer := backupHarness(t)
	const site = "https://example.com"
	accounts := &vault.Service{Store: h.store}
	for name, match := range map[string]string{"wide": vault.MatchWebsiteAgents, "narrow": vault.MatchHost} {
		if err := accounts.Save(t.Context(), vault.Account{
			Alias: name, Origins: []string{site}, Password: testPassword,
			Match: map[string]string{site: match}, CreatedVia: vault.CreatedViaCLI,
		}, false); err != nil {
			t.Fatal(err)
		}
	}
	path := h.backUp(t)
	set := func(name, match string) {
		t.Helper()
		summary, err := accounts.Lookup(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := accounts.SetMatch(t.Context(), summary, site, match); err != nil {
			t.Fatal(err)
		}
	}
	choice := func(name string) string {
		t.Helper()
		summary, err := accounts.Lookup(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		return summary.Choice(site)
	}
	asked := []confirm.Change{{Operation: confirm.SetWebsite, Alias: "wide", Origins: []string{"example.com"}}}

	// An account that is here.
	set("wide", vault.MatchHost)
	set("narrow", vault.MatchWebsiteAgents)
	confirmer.asked, confirmer.yes = nil, false
	h.prompt.answers = []string{testPassphrase, "y", "y"}
	h.run(t, ExitError, "restore", path)
	if !reflect.DeepEqual(confirmer.asked, asked) || choice("wide") != vault.MatchHost {
		t.Fatalf("asked %+v, wide is %s", confirmer.asked, choice("wide"))
	}
	confirmer.asked, confirmer.yes = nil, true
	h.prompt.answers = []string{testPassphrase, "y", "y"}
	h.run(t, ExitOK, "restore", path)
	if !reflect.DeepEqual(confirmer.asked, asked) ||
		choice("wide") != vault.MatchWebsiteAgents || choice("narrow") != vault.MatchHost {
		t.Fatalf("asked %+v, wide is %s, narrow %s", confirmer.asked, choice("wide"), choice("narrow"))
	}

	// No backup holds one whose question a restore into an empty store could
	// not show, and would leave out.
	// With this many websites the question fits a short name and not a long one.
	many := func(name string, websites int) vault.Account {
		a := vault.Account{
			Alias: name, Password: testPassword, CreatedVia: vault.CreatedViaCLI, Match: map[string]string{},
		}
		for i := range websites {
			o := fmt.Sprintf("https://example%02d.com", i)
			a.Origins, a.Match[o] = append(a.Origins, o), vault.MatchWebsiteAgents
		}
		return a
	}
	if err := accounts.Save(t.Context(), many("many", 21), false); err != nil {
		t.Fatal(err)
	}
	_, errOut := h.run(t, ExitError, "account", "edit", "many", "--name", strings.Repeat("l", 64))
	if !strings.Contains(errOut, "shorter name") {
		t.Fatalf("stderr = %q", errOut)
	}
	if err := accounts.Save(t.Context(), many("many", 24), false); err != nil {
		t.Fatal(err)
	}
	_, errOut = h.run(t, ExitError, "backup", filepath.Join(t.TempDir(), "accounts.acred"))
	if !strings.Contains(errOut, "--match website") {
		t.Fatalf("stderr = %q", errOut)
	}
	if err := accounts.Delete(t.Context(), "many"); err != nil {
		t.Fatal(err)
	}

	// A new account.
	other := &vault.MemoryStore{}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return other, nil }
	confirmer.asked, confirmer.yes = nil, false
	h.prompt.answers = []string{testPassphrase, "y"}
	h.run(t, ExitError, "restore", path)
	if !reflect.DeepEqual(confirmer.asked, asked) || len(snapshot(t, other)) != 0 {
		t.Fatalf("asked %+v", confirmer.asked)
	}
}

// An account's command is saved on the person's approval at a restore too, and
// a backup holds none of the tokens those commands get.
func TestBackupHoldsNoTokenAndRestoreAsksForCommands(t *testing.T) {
	h, confirmer := backupHarness(t)
	accounts := &vault.Service{Store: h.store}
	const value = "token-value-1234" // gitleaks:allow (test fixture)
	for _, name := range []string{"op-named", "op-unused"} {
		if err := accounts.PutToken(t.Context(), name, value, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := accounts.Save(t.Context(), vault.Account{
		Alias: "tool", Origins: []string{"https://tool.example"}, PasswordCommand: "echo x",
		Tokens: map[string]string{"OP_TOKEN": "op-named"}, CreatedVia: vault.CreatedViaCLI,
	}, false); err != nil {
		t.Fatal(err)
	}
	path := h.backUp(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	items, err := backup.Open(data, testPassphrase)
	if err != nil || len(items) != 1 || items[0].Alias != "tool" {
		t.Fatalf("items = %v, %v", items, err)
	}
	for _, part := range [][]byte{items[0].Metadata, items[0].Secret} {
		if bytes.Contains(part, []byte(value)) || bytes.Contains(part, []byte("op-unused")) {
			t.Fatal("the backup holds a token")
		}
	}

	other := &vault.MemoryStore{}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return other, nil }
	confirmer.asked, confirmer.yes = nil, false
	h.prompt.answers = []string{testPassphrase, "y"}
	out, _ := h.run(t, ExitError, "restore", path)
	want := confirm.Change{
		Operation: confirm.Save, Alias: "tool", Origins: []string{"https://tool.example"},
		Command: true, Tokens: []string{"op-named"},
	}
	if len(confirmer.asked) != 1 || !reflect.DeepEqual(confirmer.asked[0], want) {
		t.Fatalf("asked %+v", confirmer.asked)
	}
	if !strings.Contains(out, "not saved here: op-named") || len(snapshot(t, other)) != 0 {
		t.Fatalf("stdout = %q", out)
	}
	confirmer.yes = true
	h.prompt.answers = []string{testPassphrase, "y"}
	h.run(t, ExitOK, "restore", path)
	if len(snapshot(t, other)) != 1 {
		t.Fatal("not restored")
	}
}

// No backup holds an account that a restore would leave out: a command whose
// approval cannot be shown is not renamed to, and one that is there all the same
// stops a backup before anything is asked, until it has a shorter name.
func TestNoBackupHoldsACommandThatCannotBeApproved(t *testing.T) {
	h, confirmer := backupHarness(t)
	accounts := &vault.Service{Store: h.store}
	for _, a := range []vault.Account{
		{Alias: "tool", PasswordCommand: "echo x"},
		{Alias: "plain", Password: testPassword},
	} {
		a.Origins, a.CreatedVia = []string{"https://tool.example"}, vault.CreatedViaCLI
		if err := accounts.Save(t.Context(), a, false); err != nil {
			t.Fatal(err)
		}
	}
	// With these sites the question fits the name "tool" and not a long one.
	long := strings.Repeat("l", 64)
	var sites []string
	for i := range 11 {
		sites = append(sites, fmt.Sprintf("https://host%02d.example.com", i))
	}
	summary, err := accounts.Lookup(t.Context(), "tool")
	if err != nil {
		t.Fatal(err)
	}
	tool, err := accounts.Reveal(t.Context(), summary)
	if err != nil {
		t.Fatal(err)
	}
	tool.Origins = sites
	if err := accounts.Save(t.Context(), tool, false); err != nil {
		t.Fatal(err)
	}
	// The sites leave room to save "tool" as new and none to replace it.
	wide := "https://" + strings.Repeat("abcdefghij.", 28) + "a.test"
	summary, err = accounts.Lookup(t.Context(), "tool")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := commandSave("tool", []string{wide}, nil, false).Text(); err != nil {
		t.Fatal(err)
	}
	if err := accounts.Save(t.Context(), vault.Account{
		Alias: "wide", Origins: []string{wide}, PasswordCommand: "echo x", CreatedVia: vault.CreatedViaCLI,
	}, false); err != nil {
		t.Fatal(err)
	}
	_, errOut := h.run(t, ExitError, "backup", filepath.Join(t.TempDir(), "accounts.acred"))
	if !strings.Contains(errOut, `"wide"`) || !strings.Contains(errOut, "--name") || len(confirmer.asked) != 0 {
		t.Fatalf("stderr = %q", errOut)
	}
	h.run(t, ExitOK, "account", "edit", "wide", "--name", "w")
	h.backUp(t)
	confirmer.asked = nil
	if err := accounts.Delete(t.Context(), "w"); err != nil || summary.Alias != "tool" {
		t.Fatal(err)
	}

	if _, errOut = h.run(t, ExitError, "account", "edit", "tool", "--name", long); !strings.Contains(errOut, "shorter name") {
		t.Errorf("stderr = %q", errOut)
	}
	h.run(t, ExitOK, "account", "edit", "plain", "--name", long)
	h.run(t, ExitOK, "account", "edit", long, "--name", "plain")

	// As an account that was changed by other means has it.
	meta, sec, err := h.store.Get(t.Context(), "tool")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(h.store.Put(t.Context(), long, meta, sec), h.store.Delete(t.Context(), "tool")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "accounts.acred")
	h.prompt.answers = nil
	_, errOut = h.run(t, ExitError, "backup", path)
	if !strings.Contains(errOut, long) || !strings.Contains(errOut, "acred account edit") || len(confirmer.asked) != 0 {
		t.Fatalf("stderr = %q, asked %d", errOut, len(confirmer.asked))
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("a file was written")
	}

	// A file that holds one all the same: the others are restored, and the last
	// line names it, also when there is nothing else to do.
	var items []vault.Item
	for _, name := range []string{"plain", long} {
		meta, sec, err := h.store.Get(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, vault.Item{Alias: name, Metadata: meta, Secret: sec})
	}
	data, err := backup.Seal(items, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(t.TempDir(), "old.acred")
	if err := os.WriteFile(old, data, 0o600); err != nil {
		t.Fatal(err)
	}
	h.run(t, ExitOK, "account", "edit", long, "--name", "tool")
	h.backUp(t)
	empty := &vault.MemoryStore{}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return empty, nil }
	for _, answers := range [][]string{{testPassphrase, "y"}, {testPassphrase}} {
		h.prompt.answers = answers
		_, errOut := h.run(t, ExitError, "restore", old)
		lines := strings.Split(strings.TrimSpace(errOut), "\n")
		if !strings.Contains(lines[len(lines)-1], `left out "`+long+`"`) {
			t.Errorf("stderr = %q", errOut)
		}
		if got := snapshot(t, empty); len(got) != 1 || got["plain"][0] == "" {
			t.Fatalf("restored %d", len(got))
		}
	}
}

// A backup holds no token, so one that cannot be read does not stop it.
func TestBackupPassesOverADamagedToken(t *testing.T) {
	h, _ := backupHarness(t)
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, []byte(base64.StdEncoding.EncodeToString(make([]byte, 32))), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "vault")
	store, err := vault.Open(vault.Options{Name: "file", Path: dir, KeyFile: key, CacheDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	h.deps.OpenStore = func(vault.Options) (vault.Store, error) { return store, nil }
	accounts := &vault.Service{Store: store}
	if err := errors.Join(
		accounts.PutToken(t.Context(), "op", "made-up", nil), // gitleaks:allow (test fixture)
		accounts.Save(t.Context(), vault.Account{
			Alias: "plain", Origins: []string{"https://plain.example"}, Password: testPassword,
			CreatedVia: vault.CreatedViaCLI,
		}, false),
	); err != nil {
		t.Fatal(err)
	}
	// Nothing is left in the token's file, not even its name.
	sum := sha256.Sum256([]byte("token/op"))
	if err := os.Truncate(filepath.Join(dir, hex.EncodeToString(sum[:])+".acred-token"), 0); err != nil {
		t.Fatal(err)
	}
	h.backUp(t)
}
