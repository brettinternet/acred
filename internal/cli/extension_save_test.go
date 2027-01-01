package cli

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	fakeUser     = "attacker-user-7c1"
	fakePassword = "attacker-password-9d2" // gitleaks:allow (made up)
	fakeSeed     = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	answerWithin = 10 * time.Second
)

// asked is one question the host put to the person, open until it is answered
// or withdrawn.
type asked struct {
	change   confirm.Change
	deadline time.Time
	answer   chan bool
	gone     chan struct{}
}

type fakeConfirmer chan asked

func (f fakeConfirmer) Confirm(ctx context.Context, change confirm.Change) error {
	deadline, _ := ctx.Deadline()
	q := asked{change, deadline, make(chan bool), make(chan struct{})}
	f <- q
	select {
	case yes := <-q.answer:
		if yes {
			return nil
		}
		return errors.New("denied")
	case <-ctx.Done():
		close(q.gone)
		return ctx.Err()
	}
}

type reply struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    string         `json:"code"`
		Message string         `json:"message"`
		Details map[string]any `json:"details"`
	} `json:"error"`
	raw string
}

// browserHost is acred run as the browser runs it, asked what the extension asks.
type browserHost struct {
	t       *testing.T
	store   *vault.MemoryStore
	asks    fakeConfirmer
	config  string
	in      io.WriteCloser
	replies chan reply
	exit    chan int
	next    int64
	board   *fakeBoard
	reads   atomic.Int32 // of a secret
	log     *activity.Log
}

func startBrowserHost(t *testing.T, setting string, confirmer bool) *browserHost {
	t.Helper()
	// A socket's path is short, which t.TempDir is not on macOS.
	home, err := os.MkdirTemp("/tmp", "acred-h-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	h := &browserHost{
		t: t, store: &vault.MemoryStore{}, asks: make(fakeConfirmer, 8),
		config: filepath.Join(home, "config.yaml"), replies: make(chan reply, 8), exit: make(chan int, 1),
		board: &fakeBoard{}, log: &activity.Log{Path: filepath.Join(home, "activity.jsonl")},
	}
	t.Setenv("HOME", home)
	t.Setenv("ACRED_CONFIG", h.config)
	for _, name := range []string{"ACRED_STORE", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "SSH_CONNECTION", "SSH_TTY"} {
		t.Setenv(name, "")
	}
	h.setting(setting)
	deps := Dependencies{
		OpenStore: func(vault.Options) (vault.Store, error) { return readCounter{h.store, &h.reads}, nil },
		Queue:     &totp.Queue{CacheDir: home},
		// Never the person's pasteboard.
		Clipboard: h.board,
		Activity:  h.log,
	}
	if confirmer {
		deps.Confirmer = h.asks
	}
	stdin, in := io.Pipe()
	out, stdout := io.Pipe()
	deps.Stdin, h.in = stdin, in
	go func() {
		h.exit <- RunWithDeps(context.Background(), []string{"acred", extension.Origin},
			BuildInfo{}, deps, stdout, io.Discard)
		_ = stdout.Close()
	}()
	go func() {
		defer close(h.replies)
		for {
			var size [4]byte
			if _, err := io.ReadFull(out, size[:]); err != nil {
				return
			}
			data := make([]byte, binary.NativeEndian.Uint32(size[:]))
			if _, err := io.ReadFull(out, data); err != nil {
				return
			}
			r := reply{raw: string(data)}
			if json.Unmarshal(data, &r) != nil {
				return
			}
			h.replies <- r
		}
	}()
	t.Cleanup(h.close)
	h.send("hello", map[string]any{"protocol": 12, "script": "x", "name": "test", "product": "Chromium/1.0"})
	if r := h.reply(); r.Error != nil {
		t.Fatalf("hello = %s", r.raw)
	}
	return h
}

// close ends the browser's end of the stream, and with it the host.
func (h *browserHost) close() {
	_ = h.in.Close()
	select {
	case code := <-h.exit:
		h.exit <- code
	case <-time.After(answerWithin):
		h.t.Error("the host did not end")
	}
}

func (h *browserHost) setting(value string) {
	h.t.Helper()
	content := ""
	if value != "" {
		content = "extension:\n  save: " + value + "\n"
	}
	if err := os.WriteFile(h.config, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *browserHost) send(op string, args any) int64 {
	h.t.Helper()
	h.next++
	data, err := json.Marshal(map[string]any{"id": h.next, "op": op, "args": args})
	if err != nil {
		h.t.Fatal(err)
	}
	frame := binary.NativeEndian.AppendUint32(nil, uint32(len(data)))
	if _, err := h.in.Write(append(frame, data...)); err != nil {
		h.t.Fatal(err)
	}
	return h.next
}

// reply is the next message of the host, which never holds a secret. The list
// alone gives a username.
func (h *browserHost) reply() reply {
	h.t.Helper()
	select {
	case r := <-h.replies:
		checked := r.raw
		if strings.Contains(checked, `"accounts":`) {
			checked = strings.ReplaceAll(checked, `"username":"`+fakeUser+`",`, "")
		}
		for _, secret := range []string{fakeUser, fakePassword, fakeSeed, "kept-password"} {
			if strings.Contains(checked, secret) {
				h.t.Fatalf("a reply holds %q: %s", secret, r.raw)
			}
		}
		return r
	case <-time.After(answerWithin):
		h.t.Fatal("no reply")
		return reply{}
	}
}

func (h *browserHost) question() asked {
	h.t.Helper()
	select {
	case q := <-h.asks:
		return q
	case r := <-h.replies:
		h.t.Fatalf("answered without asking: %s", r.raw)
	case <-time.After(answerWithin):
		h.t.Fatal("not asked")
	}
	return asked{}
}

// wants requires the reply to id to fail with code, or succeed if code is empty.
func (h *browserHost) wants(id int64, code string) reply {
	h.t.Helper()
	r := h.reply()
	got := ""
	if r.Error != nil {
		got = r.Error.Code
	}
	if r.ID != id || got != code {
		h.t.Fatalf("reply = %s, want %d %q", r.raw, id, code)
	}
	return r
}

// account is what the store holds under alias, or nil.
func (h *browserHost) account(alias string) *vault.Account {
	h.t.Helper()
	service := &vault.Service{Store: h.store}
	summary, err := service.Current(h.t.Context(), alias)
	if err != nil {
		h.t.Fatal(err)
	}
	if summary == nil {
		return nil
	}
	account, err := service.Reveal(h.t.Context(), *summary)
	if err != nil {
		h.t.Fatal(err)
	}
	return &account
}

func (h *browserHost) keep(alias, password string) {
	h.t.Helper()
	err := (&vault.Service{Store: h.store}).Save(h.t.Context(), vault.Account{
		Alias: alias, Origins: []string{"https://bank.example"}, Password: password, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		h.t.Fatal(err)
	}
}

func extensionArgs(alias string) map[string]any {
	return map[string]any{
		"alias": alias, "origins": []string{"https://bank.example/"},
		"username": fakeUser, "password": fakePassword, "totp": fakeSeed,
		// The tests save several accounts of one username on one site.
		"anyway": true,
	}
}

// replacing is extensionArgs for an edit of the account as it is stored now.
func (h *browserHost) replacing(alias string) map[string]any {
	h.t.Helper()
	args := extensionArgs(alias)
	args["replaces"] = map[string]any{"alias": alias, "saved_at": h.account(alias).SavedAt}
	return args
}

func TestExtensionSaveSettings(t *testing.T) {
	for _, setting := range []string{"", "confirm", "allow", "deny", "yes"} {
		t.Run(setting, func(t *testing.T) {
			h := startBrowserHost(t, setting, true)
			h.keep("old", "kept-password")
			for _, step := range []struct {
				op   string
				args map[string]any
			}{{"save", extensionArgs("new")}, {"save", h.replacing("old")}, {"remove", map[string]any{"alias": "new"}}} {
				id := h.send(step.op, step.args)
				switch setting {
				case "allow":
					h.wants(id, "")
				case "deny":
					h.wants(id, acrederr.NotPermitted)
				case "yes":
					h.wants(id, "usage")
				default:
					q := h.question()
					if h.account("new") != nil && step.op == "save" && q.change.Operation != confirm.Edit {
						t.Fatal("saved before the answer")
					}
					if left := time.Until(q.deadline); left > 2*time.Minute || left < time.Minute {
						t.Fatalf("%v to answer", left)
					}
					want := confirm.Change{
						Operation: step.op, Alias: "new", Origins: []string{"https://bank.example"},
					}
					if step.args["alias"] == "old" {
						want.Operation, want.Alias = confirm.Edit, "old"
						want.Changed, want.Given = []string{"password"}, []string{"username", "totp"}
					}
					if !reflect.DeepEqual(q.change, want) {
						t.Fatalf("asked %+v, want %+v", q.change, want)
					}
					q.answer <- true
					h.wants(id, "")
				}
			}
			added, old := h.account("new"), h.account("old")
			applied := setting != "deny" && setting != "yes"
			if added != nil || applied != (old.Password == fakePassword) {
				t.Fatalf("new = %v, old = %v", added, old)
			}
			if applied && (old.CreatedVia != vault.CreatedViaCLI || old.Username != fakeUser || old.TOTP == nil) {
				t.Fatalf("old = %v", old)
			}
		})
	}
}

// A passkey cannot be made again from what a client holds, so only the terminal
// may lose one.
func TestNoClientDropsAPasskey(t *testing.T) {
	h := startBrowserHost(t, "allow", false)
	h.keep("new", "kept-password")
	accounts := &vault.Service{Store: h.store}
	summary, err := accounts.Lookup(t.Context(), "new")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = accounts.SetPasskey(t.Context(), summary, &vault.Passkey{
		RPID: "bank.example", CredentialID: []byte{1}, Algorithm: -48, UserHandle: []byte{2}, PrivateKey: []byte{3},
	})
	if err != nil {
		t.Fatal(err)
	}
	// An edit keeps it.
	h.wants(h.send("save", h.replacing("new")), "")
	h.wants(h.send("remove", map[string]any{"alias": "new"}), acrederr.NotPermitted)
	deps := Dependencies{OpenStore: func(vault.Options) (vault.Store, error) { return h.store, nil }}
	s := serveMCP(t, deps, "--allow-save", "*", "--allow-overwrite")
	if e := s.fail(t, "save_account", saveArgs("new", "https://bank.example")); e.Code != acrederr.NotPermitted {
		t.Fatalf("save_account = %+v", e)
	}
	if a := h.account("new"); a == nil || a.Passkey == nil || a.Password != fakePassword {
		t.Fatalf("account = %v", a)
	}
}

func TestExtensionSaveNotConfirmed(t *testing.T) {
	h := startBrowserHost(t, "", true)
	h.keep("old", "kept-password")
	unchanged := func() {
		t.Helper()
		if h.account("new") != nil || h.account("old").Password != "kept-password" {
			t.Fatal("changed")
		}
	}

	for _, step := range []struct {
		op   string
		args any
	}{{"save", extensionArgs("new")}, {"save", h.replacing("old")}, {"remove", map[string]any{"alias": "old"}}} {
		id := h.send(step.op, step.args)
		h.question().answer <- false
		h.wants(id, acrederr.NotPermitted)
		unchanged()
	}

	// A second request, for another account, while the first is asked about.
	first := h.send("save", extensionArgs("new"))
	q := h.question()
	for _, args := range []any{extensionArgs("other"), extensionArgs("new")} {
		second := h.send("save", args)
		h.wants(second, acrederr.NotPermitted)
	}
	h.wants(h.send("remove", map[string]any{"alias": "old"}), acrederr.NotPermitted)
	if len(h.asks) != 0 {
		t.Fatal("a second question was lined up")
	}
	q.answer <- true
	h.wants(first, "")
	if h.account("other") != nil || h.account("old") == nil {
		t.Fatal("a refused request changed something")
	}

	// The account changes between the question and the answer: absent to
	// saved, one saved to another, and one removed.
	for _, step := range []struct {
		op, alias, code string
		args            func() any
		change          func()
	}{
		{"save", "late", acrederr.NotPermitted, func() any { return extensionArgs("late") },
			func() { h.keep("late", "kept-password") }},
		{"save", "old", "error", func() any { return h.replacing("old") }, func() { h.keep("old", "kept-password") }},
		{"remove", "old", acrederr.NotPermitted, func() any { return map[string]any{"alias": "old"} },
			func() { h.keep("old", "kept-password") }},
		{"save", "old", "error", func() any { return h.replacing("old") }, func() {
			if err := h.store.Delete(t.Context(), "old"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		if step.alias == "old" {
			h.keep("old", "kept-password")
		}
		id := h.send(step.op, step.args())
		q := h.question()
		step.change()
		q.answer <- true
		h.wants(id, step.code)
		if a := h.account(step.alias); a != nil && a.Password != "kept-password" {
			t.Fatalf("%s %s was applied to an account the person was not told of", step.op, step.alias)
		}
	}

	// The setting is turned to deny while the person is asked.
	id := h.send("save", extensionArgs("denied"))
	q = h.question()
	h.setting("deny")
	q.answer <- true
	h.wants(id, acrederr.NotPermitted)
	if h.account("denied") != nil {
		t.Fatal("saved against deny")
	}

	// The browser goes away while the person is asked: the question does too.
	h.setting("confirm")
	h.send("save", extensionArgs("gone"))
	q = h.question()
	h.close()
	select {
	case <-q.gone:
	case <-time.After(answerWithin):
		t.Fatal("the question stayed")
	}
	if h.account("gone") != nil {
		t.Fatal("saved with the browser gone")
	}
}

func TestExtensionSaveWithoutConfirmer(t *testing.T) {
	h := startBrowserHost(t, "", false)
	h.keep("old", "kept-password")
	for _, id := range []int64{h.send("save", h.replacing("old")), h.send("remove", map[string]any{"alias": "old"})} {
		r := h.reply()
		if r.Error == nil || r.Error.Code != acrederr.NotPermitted || !strings.Contains(r.Error.Message, "extension.save") {
			t.Fatalf("reply to %d = %s", id, r.raw)
		}
	}
	if h.account("old").Password != "kept-password" {
		t.Fatal("changed with no way to ask")
	}
}

// What the popup says for an http site on another computer, pasted into a shell,
// saves the account, and repeats no more of a site than its origin.
func TestExtensionSaveHTTPSiteCommand(t *testing.T) {
	const site = "http://intranet.example:8080"
	for name, c := range map[string]struct {
		sites []string
		asks  bool // the command has no site, so account add asks for it
	}{
		"one":      {[]string{"HTTP://Intranet.example:8080/"}, false},
		"several":  {[]string{"https://a.example", site}, true},
		"too long": {[]string{"http://" + strings.Repeat("a", 60) + ".example"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			h := startBrowserHost(t, "allow", false)
			args := extensionArgs("new")
			args["origins"] = c.sites
			said := h.wants(h.send("save", args), "usage").Error.Message
			_, command, ok := strings.Cut(said, "run ")
			command, asks := strings.CutSuffix(command, " in a terminal")
			if !ok || asks != c.asks {
				t.Fatalf("message = %q", said)
			}
			// As a shell reads it.
			words, err := exec.CommandContext(t.Context(), "sh", "-c", `acred() { printf '%s\n' acred "$@"; }; `+command).Output()
			if err != nil {
				t.Fatal(err)
			}
			cli := newHarness(t)
			cli.prompt.answers = []string{"new", "ann", testPassword, ""}
			if asks {
				cli.prompt.answers = append([]string{site}, cli.prompt.answers...)
			}
			cli.run(t, ExitOK, strings.Split(strings.TrimSuffix(string(words), "\n"), "\n")[1:]...)
			saved, err := (&vault.Service{Store: cli.store}).Current(t.Context(), "new")
			if err != nil || saved == nil || !slices.Equal(saved.Origins, []string{site}) {
				t.Fatalf("saved %+v, %v; want %s", saved, err, site)
			}
		})
	}
}

// What the extension may not send is refused whole, and no refusal repeats a
// value: reply checks that of every message.
func TestExtensionSaveRefusesArguments(t *testing.T) {
	h := startBrowserHost(t, "allow", false)
	with := func(change map[string]any) map[string]any {
		args := extensionArgs("new")
		for k, v := range change {
			args[k] = v
		}
		return args
	}
	for _, args := range []any{
		with(map[string]any{"password_command": "echo hi"}),
		with(map[string]any{"username_command": "echo hi"}),
		with(map[string]any{"totp_command": "echo hi"}),
		// A field name that is reserved, taken twice, or malformed, and a value
		// that is too long.
		with(map[string]any{"fields": map[string]string{"Password": fakePassword}}),
		with(map[string]any{"fields": map[string]string{fakeUser: "1"}, "secret_fields": map[string]string{strings.ToUpper(fakeUser) + " ": "2"}}),
		with(map[string]any{"secret_fields": map[string]string{fakeUser + "," + fakePassword: "1"}}),
		with(map[string]any{"fields": map[string]string{"a": strings.Repeat(fakePassword, 30)}}),
		with(map[string]any{"secret_fields": map[string]string{"a": strings.Repeat(fakePassword, 300)}}),
		json.RawMessage(`{"alias":"new","origins":["https://bank.example"],"secret_fields":{"a":"1","a":"2"}}`),
		with(map[string]any{"created_via": "cli"}),
		with(map[string]any{"allow_http": true}),
		with(map[string]any{"alias": fakeUser + " " + fakePassword}),
		with(map[string]any{"origins": []string{"https://" + fakeUser + ":" + fakePassword + "@bank.example"}}),
		with(map[string]any{"origins": []string{"http://bank.example"}}),
		with(map[string]any{"origins": []string{}}),
		with(map[string]any{"origins": []string{"https://*.co.uk"}}),
		with(map[string]any{"password": 5, "username": fakeUser}),
		[]any{fakePassword},
		fakePassword,
	} {
		r := h.wants(h.send("save", args), "usage")
		if h.account("new") != nil {
			t.Fatalf("saved despite %s", r.raw)
		}
	}
	r := h.wants(h.send("save", with(map[string]any{"password": fakePassword + "\t"})), "error")
	if !strings.Contains(r.Error.Message, "control characters") || h.account("new") != nil {
		t.Fatalf("password with a tab: %s", r.raw)
	}
	// A seed that does not parse, and no value at all, are errors as elsewhere.
	h.wants(h.send("save", with(map[string]any{"totp": fakeSeed + "!"})), "error")
	h.wants(h.send("save", map[string]any{"alias": "new", "origins": []string{"https://bank.example"}}), "error")
	h.wants(h.send("remove", map[string]any{"alias": "new", "password": fakePassword}), "usage")
	h.wants(h.send("remove", map[string]any{"alias": "new"}), acrederr.UnknownAccount)
	for _, op := range []string{"get", "reveal", "export"} {
		h.wants(h.send(op, map[string]any{"alias": "new"}), "error")
	}
}

// Further fields are stored as account add stores them, their names trimmed.
func TestExtensionSaveFields(t *testing.T) {
	h := startBrowserHost(t, "allow", false)
	h.wants(h.send("save", map[string]any{
		"alias": "new", "origins": []string{"https://bank.example"},
		"fields": map[string]string{" account ": "123"}, "secret_fields": map[string]string{"pin": fakePassword},
	}), "")
	got := h.account("new")
	if !reflect.DeepEqual(got.Values, map[string]string{"account": "123"}) ||
		!reflect.DeepEqual(got.SecretValues, map[string]string{"pin": fakePassword}) {
		t.Fatalf("stored = %v, %d secret fields", got.Values, len(got.SecretValues))
	}
}

// An account saved in the browser is not one save_account may replace.
func TestExtensionAccountNeedsOverwriteOverMCP(t *testing.T) {
	h := startBrowserHost(t, "allow", false)
	h.wants(h.send("save", extensionArgs("new")), "")
	listed := h.wants(h.send("list", map[string]any{"url": "https://bank.example"}), "")
	if string(listed.Result) != `{"accounts":[{"alias":"new","username":"`+fakeUser+`","origins":["https://bank.example"],"totp":true}],"others":[],"add":true}` {
		t.Fatalf("list = %s", listed.Result)
	}
	deps := Dependencies{OpenStore: func(vault.Options) (vault.Store, error) { return h.store, nil }}
	s := serveMCP(t, deps, "--allow-save", "*")
	if e := s.fail(t, "save_account", saveArgs("new", "https://bank.example")); e.Code != acrederr.NotPermitted {
		t.Fatalf("save_account = %+v", e)
	}
}

// The list names the accounts of other sites, with no username of theirs, which
// reply refuses, and says whether the page's origin could be saved.
func TestExtensionListNamesTheOthers(t *testing.T) {
	h := startBrowserHost(t, "", false)
	err := (&vault.Service{Store: h.store}).Save(h.t.Context(), vault.Account{
		Alias: "work", Origins: []string{"https://bank.example", "https://other.example"},
		Username: fakeUser, Password: fakePassword, Agents: vault.AgentsDeny, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	const others = `{"accounts":[],"others":[{"alias":"work","origins":["https://bank.example","https://other.example"]}]`
	for _, tc := range []struct{ setting, url, want string }{
		{"", "https://shop.example", others + `,"add":true}`},
		// A tab that shows no website.
		{"", "", others + `}`},
		// Nor is anything offered that a save would refuse.
		{"", "http://shop.example", others + `}`},
		{"deny", "https://shop.example", others + `}`},
	} {
		h.setting(tc.setting)
		got := h.wants(h.send("list", map[string]any{"url": tc.url}), "")
		if string(got.Result) != tc.want {
			t.Errorf("list %q under %q = %s, want %s", tc.url, tc.setting, got.Result, tc.want)
		}
	}
}

// A list past what the browser takes from a host still answers, with the site's
// accounts whole and, in order, as many of the others as fit.
func TestExtensionListFitsTheLimit(t *testing.T) {
	h := startBrowserHost(t, "", false)
	h.keep("work", fakePassword)
	err := (&vault.Service{Store: h.store}).Save(h.t.Context(), vault.Account{
		Alias: "elsewhere", Origins: []string{"https://other.example"}, Password: fakePassword,
		CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	meta, secret, err := h.store.Get(t.Context(), "elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("h", 60) + "." + strings.Repeat("o", 60)
	meta = bytes.ReplaceAll(meta, []byte("other.example"), []byte(long+".example"))
	const total = 4000
	for i := range total - 1 {
		// Names as long as any, and as an earlier build could store them, which
		// JSON writes longer than they are.
		name := strings.Repeat("n", 59)
		if i%2 == 0 {
			name = strings.Repeat("<\u2028\"", 12)
		}
		if err := h.store.Put(t.Context(), fmt.Sprintf("%s%05d", name, i), meta, secret); err != nil {
			t.Fatal(err)
		}
	}
	reply := h.wants(h.send("list", map[string]any{"url": "https://bank.example"}), "")
	var listed listResult
	if err := json.Unmarshal(reply.Result, &listed); err != nil {
		t.Fatal(err)
	}
	const limit = 1 << 20
	if len(reply.raw) > limit || len(listed.Accounts) != 1 || listed.Accounts[0].Alias != "work" {
		t.Fatalf("%d bytes, accounts = %+v", len(reply.raw), listed.Accounts)
	}
	fit := len(listed.Others)
	if fit == 0 || listed.Omitted != total-fit {
		t.Fatalf("%d others and %d omitted of %d", fit, listed.Omitted, total)
	}
	names := make([]string, fit)
	for i, a := range listed.Others {
		names[i] = a.Alias
	}
	if !slices.IsSorted(names) || names[0] != "<\u2028\"<\u2028\"<\u2028\"<\u2028\"<\u2028\"<\u2028\"<\u2028\"<\u2028\"<\u2028\"<\u2028\"<\u2028\"<\u2028\"00000" {
		t.Fatalf("others start with %q", names[0])
	}
	// No other entry would have fit.
	last, err := json.Marshal(listed.Others[fit-1])
	if err != nil {
		t.Fatal(err)
	}
	if len(reply.raw)+2*len(last) < limit {
		t.Fatalf("%d bytes leave room for more", len(reply.raw))
	}
}
