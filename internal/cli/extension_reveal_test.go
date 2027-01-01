package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/clipboard"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// readCounter counts the reads of a secret.
type readCounter struct {
	*vault.MemoryStore
	reads *atomic.Int32
}

func (s readCounter) Get(ctx context.Context, alias string) ([]byte, []byte, error) {
	s.reads.Add(1)
	return s.MemoryStore.Get(ctx, alias)
}

// fakeBoard is a clipboard in memory.
type fakeBoard struct {
	mu    sync.Mutex
	held  string
	count int
}

func (b *fakeBoard) Copy(value string, _ bool) (clipboard.Copy, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.held = value
	b.count++
	return clipboard.Copy{Known: true, ID: b.count}, nil
}

func (b *fakeBoard) Clear(id int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if id == 0 || id == b.count {
		b.held = ""
	}
	return false
}

func (b *fakeBoard) holds() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held
}

func (h *browserHost) revealSetting(value string) {
	h.t.Helper()
	content := ""
	if value != "" {
		content = "extension:\n  reveal: " + value + "\n"
	}
	if err := os.WriteFile(h.config, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// shows saves the account "work", whose password a command prints and leaves a
// mark, and returns the mark and what a show or copy of field sends.
func (h *browserHost) shows() (ran string, of func(field string) map[string]any) {
	h.t.Helper()
	ran = filepath.Join(h.t.TempDir(), "ran")
	seed, err := parseSeed(fakeSeed)
	if err != nil {
		h.t.Fatal(err)
	}
	err = (&vault.Service{Store: h.store}).Save(h.t.Context(), vault.Account{
		Alias: "work", Origins: []string{"https://bank.example"}, Username: "ann", TOTP: seed,
		PasswordCommand: "touch " + vault.ShellQuote(ran) + "; echo made-up-password", // gitleaks:allow
		SecretValues:    map[string]string{"pin": "804627915"}, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		h.t.Fatal(err)
	}
	return ran, h.sends()
}

// sends is what a show or copy of a field of "work" sends, as it is stored now.
func (h *browserHost) sends() func(field string) map[string]any {
	h.t.Helper()
	summary, err := (&vault.Service{Store: h.store}).Lookup(h.t.Context(), "work")
	if err != nil {
		h.t.Fatal(err)
	}
	return func(field string) map[string]any {
		return map[string]any{"alias": "work", "field": field, "saved_at": summary.SavedAt}
	}
}

// untouched fails if a secret was read, a command ran, or a code was reserved.
func (h *browserHost) untouched(ran string) {
	h.t.Helper()
	if n := h.reads.Load(); n != 0 {
		h.t.Errorf("the secret was read %d times", n)
	}
	for _, path := range []string{ran, filepath.Join(filepath.Dir(h.config), "acred", "totp")} {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			h.t.Errorf("%s: %v", path, err)
		}
	}
}

func (h *browserHost) value(id int64) shownValue {
	h.t.Helper()
	var got shownValue
	if err := json.Unmarshal(h.wants(id, "").Result, &got); err != nil {
		h.t.Fatal(err)
	}
	return got
}

// Without an approval, no secret is read, no command runs, and no code is
// reserved.
func TestExtensionRevealTakesAnApproval(t *testing.T) {
	h := startBrowserHost(t, "", true)
	ran, of := h.shows()
	fields := []string{"password", "pin", "totp"}

	for _, field := range fields {
		for _, op := range []string{confirm.Show, confirm.Copy} {
			id := h.send(op, of(field))
			q := h.question()
			if q.change.Operation != op || q.change.Alias != "work" || q.change.Field != field {
				t.Fatalf("asked %+v", q.change)
			}
			q.answer <- false
			h.wants(id, acrederr.NotPermitted)
		}
	}
	h.untouched(ran)

	// A deny that comes while the person is asked holds.
	for _, field := range fields {
		h.revealSetting("")
		id := h.send(confirm.Show, of(field))
		q := h.question()
		h.revealSetting(revealDeny)
		q.answer <- true
		if r := h.wants(id, acrederr.NotPermitted); !strings.Contains(r.raw, "extension.reveal is deny") {
			t.Errorf("reply = %s", r.raw)
		}
	}
	for _, field := range fields {
		h.wants(h.send(confirm.Copy, of(field)), acrederr.NotPermitted)
	}
	// Nor is anything read of an account saved again while the person was asked.
	h.revealSetting("")
	for _, field := range fields {
		id := h.send(confirm.Show, of(field))
		q := h.question()
		accounts := &vault.Service{Store: h.store}
		summary, err := accounts.Lookup(t.Context(), "work")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := accounts.SetAgents(t.Context(), summary, map[bool]string{
			true: vault.AgentsDeny, false: vault.AgentsConfirm,
		}[summary.Agents == vault.AgentsConfirm]); err != nil {
			t.Fatal(err)
		}
		// The test's own read, above.
		h.reads.Store(0)
		q.answer <- true
		h.wants(id, acrederr.NotPermitted)
		of = h.sends()
	}
	h.untouched(ran)
	h.revealSetting("sometimes")
	if r := h.wants(h.send(confirm.Show, of("pin")), "usage"); strings.Contains(r.raw, "sometimes") {
		t.Errorf("repeats the value: %s", r.raw)
	}
	// Of an account that is not the one that was viewed, nobody is asked.
	h.revealSetting("")
	stale := of("pin")
	stale["saved_at"] = time.Unix(1, 0)
	h.wants(h.send(confirm.Show, stale), acrederr.NotPermitted)
	delete(stale, "saved_at")
	h.wants(h.send(confirm.Show, stale), "usage")
	h.untouched(ran)
	if len(h.asks) != 0 || h.board.holds() != "" {
		t.Fatalf("asked %d, copied %q", len(h.asks), h.board.holds())
	}

	// Approved, each is shown, and a code is of a period that no fill is given.
	show := func(field string) shownValue {
		id := h.send(confirm.Show, of(field))
		h.question().answer <- true
		return h.value(id)
	}
	// reply refuses a password of the tests, which these are not.
	if got := show("password"); got.Value != "made-up-password" || got.ExpiresAt != nil {
		t.Errorf("password = %+v", got)
	}
	if got := show("pin"); got.Value != "804627915" {
		t.Errorf("pin = %+v", got)
	}
	code := show("totp")
	if len(code.Value) != 6 || code.ExpiresAt == nil {
		t.Fatalf("code = %+v", code)
	}
	queue := &totp.Queue{CacheDir: filepath.Dir(h.config)}
	next, err := queue.Reserve("work", 30*time.Second)
	if err != nil || next.Start.Before(*code.ExpiresAt) {
		t.Errorf("a fill is given %v, %v; the code ends %v", next, err, code.ExpiresAt)
	}
}

// A copy answers without the value, and what was copied does not outlast its
// time or the host.
func TestExtensionCopy(t *testing.T) {
	after := clearAfter
	t.Cleanup(func() { clearAfter = after })
	h := startBrowserHost(t, "", false)
	_, of := h.shows()
	h.revealSetting(revealAllow)
	copied := func() {
		t.Helper()
		r := h.wants(h.send(confirm.Copy, of("pin")), "")
		if string(r.Result) != `{"copied":"pin"}` {
			t.Fatalf("reply = %s", r.raw)
		}
		if got := h.board.holds(); got != "804627915" {
			t.Fatalf("the clipboard holds %q", got)
		}
	}
	clearAfter = 10 * time.Millisecond
	copied()
	for deadline := time.Now().Add(answerWithin); h.board.holds() != ""; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not cleared after its time")
		}
	}
	clearAfter = time.Hour
	copied()
	h.close()
	if got := h.board.holds(); got != "" {
		t.Errorf("after the host ended the clipboard holds %q", got)
	}
}

// A username that a command prints takes no approval, so the extension has no
// command run for it, whatever the setting.
func TestExtensionRunsNoUsernameCommand(t *testing.T) {
	h := startBrowserHost(t, "", true)
	ran := filepath.Join(t.TempDir(), "ran")
	err := (&vault.Service{Store: h.store}).Save(t.Context(), vault.Account{
		Alias: "work", Origins: []string{"https://bank.example"},
		UsernameCommand: "touch " + vault.ShellQuote(ran) + "; echo made-up-name",
		Password:        "made-up-password", CreatedVia: vault.CreatedViaCLI, // gitleaks:allow
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	of := h.sends()
	for _, setting := range []string{"", revealConfirm, revealAllow, revealDeny} {
		h.revealSetting(setting)
		for _, op := range []string{confirm.Show, confirm.Copy} {
			h.wants(h.send(op, of("username")), acrederr.NotPermitted)
		}
	}
	h.untouched(ran)
	if len(h.asks) != 0 || h.board.holds() != "" {
		t.Errorf("asked %d, copied %q", len(h.asks), h.board.holds())
	}
}

// view says what is possible, and neither under deny or where nobody can be
// asked.
func TestExtensionViewSaysWhatMayBeDone(t *testing.T) {
	for _, tc := range []struct {
		setting   string
		confirmer bool
		may       []string
		asks      bool
	}{
		{"", true, []string{"show", "copy"}, true},
		{revealAllow, false, []string{"show", "copy"}, false},
		{"", false, []string{}, false},
		{revealDeny, true, []string{}, false},
	} {
		h := startBrowserHost(t, "", tc.confirmer)
		h.shows()
		h.revealSetting(tc.setting)
		got := h.viewed("work")
		if !slices.Equal(got.May, tc.may) || got.Asks != tc.asks {
			t.Errorf("%q, confirmer %v: may = %v, asks %v", tc.setting, tc.confirmer, got.May, got.Asks)
		}
		h.close()
	}
}

// A showing and a copying are each one entry of the record, with the field and
// no value.
func TestExtensionRevealIsRecorded(t *testing.T) {
	h := startBrowserHost(t, "", true)
	_, of := h.shows()
	id := h.send(confirm.Show, of("pin"))
	h.question().answer <- true
	h.wants(id, "")
	id = h.send(confirm.Copy, of("totp"))
	h.question().answer <- false
	h.wants(id, acrederr.NotPermitted)

	path := filepath.Join(filepath.Dir(h.config), "activity.jsonl")
	entries, err := (&activity.Log{Path: path}).Entries() // newest first
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, strings.Join(append([]string{e.Client, e.Operation, e.Alias, e.Result}, e.Fields...), " "))
	}
	want := []string{"extension copy work not_permitted totp", "extension show work ok pin"}
	if !slices.Equal(got, want) {
		t.Errorf("recorded %q", got)
	}
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "804627915") {
		t.Errorf("the record holds a value: %v", err)
	}
}
