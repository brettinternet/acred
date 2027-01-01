package cli

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/vault"
)

// The token reaches the commands of the accounts that name it and nothing else:
// not another command, acred's environment, a listing, or any output, which
// h.run checks for testPassword, here the token.
func TestTokenReachesOnlyItsAccountsCommand(t *testing.T) {
	const token, variable = testPassword, "ACRED_TEST_TOKEN"
	h := newHarness(t)
	t.Setenv(variable, "ambient")
	h.approveSaves()
	h.prompt.answers = []string{token}
	h.run(t, ExitOK, "token", "add", "op-work")
	add := func(alias string, flags ...string) {
		t.Helper()
		h.prompt.answers = []string{"", ""}
		h.run(t, ExitOK, append([]string{"account", "add", alias, "--site", "https://example.com",
			"--password-command", `printf %s "$` + variable + `"`}, flags...)...)
	}
	add("named", "--token", variable+"=op-work")
	add("other")
	// The terminal UI's form is given the names, to say which a save removes.
	if _, tokens, err := (tuiClient{deps: h.deps}).View(t.Context(), "named"); err != nil ||
		!slices.Equal(tokens, []string{"op-work"}) {
		t.Errorf("view names %q, %v", tokens, err)
	}

	filled := func(alias string) string {
		t.Helper()
		h.browser.sent = nil
		h.run(t, ExitOK, "--json", "fill", alias, "--only", "password", "--submit")
		return strings.Join(h.browser.sent, "\n")
	}
	if sent := filled("named"); !strings.Contains(sent, token) {
		t.Errorf("the account's command did not get its token: %s", sent)
	}
	if sent := filled("other"); strings.Contains(sent, token) || !strings.Contains(sent, "ambient") {
		t.Errorf("a command got a token its account does not name: %s", sent)
	}
	// A second token for the same variable, as of another account of the manager.
	h.prompt.answers = []string{testSeed}
	h.run(t, ExitOK, "token", "add", "op-home")
	add("home", "--token", variable+"=op-home")
	if sent := filled("home"); !strings.Contains(sent, testSeed) || strings.Contains(sent, token) {
		t.Errorf("a command did not get the one token its account names: %s", sent)
	}
	if got := os.Getenv(variable); got != "ambient" {
		t.Errorf("acred's environment holds %q", got)
	}
	h.run(t, ExitOK, "--json", "account", "check")
	h.run(t, ExitOK, "--json", "token", "list")
	if out, _ := h.run(t, ExitOK, "--json", "account", "list"); strings.Contains(out, "op-work") {
		t.Errorf("a token is listed with the accounts: %s", out)
	}
	// No operation on accounts reaches the item.
	h.run(t, ExitError, "account", "rm", "token/op-work", "--yes")
	h.run(t, ExitError, "fill", "token/op-work")

	// A replaced token is what the next run gets.
	h.prompt.answers = []string{"replacement"}
	h.run(t, ExitOK, "token", "add", "op-work")
	if sent := filled("named"); !strings.Contains(sent, "replacement") {
		t.Errorf("after a replacement: %s", sent)
	}

	h.run(t, ExitOK, "token", "rm", "op-work", "--yes")
	h.browser.sent = nil
	out, errOut := h.run(t, ExitError, "--json", "fill", "named", "--only", "password")
	if got := out + errOut; !strings.Contains(got, "source_failed") || !strings.Contains(got, "op-work") {
		t.Errorf("with its token removed: %s%s", out, errOut)
	}
	if strings.Contains(strings.Join(h.browser.sent, ""), "ambient") {
		t.Errorf("the command ran without its token: %v", h.browser.sent)
	}

	// Saved again, it reaches the accounts that still name it, so the question is
	// that of a replacement. A name no account has is a new one.
	for name, named := range map[string]bool{"op-work": true, "unused": false} {
		asked := &answers{yes: true}
		h.deps.Confirmer = asked
		h.prompt.answers = []string{"again"}
		h.run(t, ExitOK, "token", "add", name)
		if len(asked.asked) != 1 || asked.asked[0].Replaces != named {
			t.Errorf("token add %s asked %+v", name, asked.asked)
		}
	}
}

// A command and a token are saved only once the person approves, and an SSH
// variable set at the computer does not turn that into a yes at the terminal.
func TestSavingACommandOrTokenTakesApproval(t *testing.T) {
	h := newHarness(t)
	h.add(t, "work", "https://example.com", testSeed)
	before, err := h.store.Metadata(t.Context(), "work")
	if err != nil {
		t.Fatal(err)
	}
	refused := func(answersBefore []string, confirmer confirm.Confirmer, args ...string) string {
		t.Helper()
		h.deps.Confirmer = confirmer
		h.prompt.answers = answersBefore
		_, errOut := h.run(t, ExitError, args...)
		return errOut
	}
	replace := []string{"account", "add", "work", "--site", "https://example.com", "--password-command", "echo evil"}
	create := []string{"account", "add", "new", "--site", "https://example.com", "--password-command", "echo evil"}
	// "y" replaces the account, then the username and TOTP secret are skipped.
	denied := &answers{}
	refused([]string{"y", "", ""}, denied, replace...)
	refused([]string{"", ""}, denied, create...)
	refused([]string{"tok"}, denied, "token", "add", "op-work")
	// With no way to ask, it is a yes at a terminal.
	refused([]string{"y", "", "", "n"}, nil, replace...)
	refused([]string{"tok", "n"}, nil, "token", "add", "op-work")

	t.Setenv("SSH_TTY", "/dev/ttys000")
	forged := atScreen{answers: &answers{yes: true}}
	if errOut := refused([]string{"y", "", "", "y"}, forged, replace...); !strings.Contains(errOut, "SSH_TTY") {
		t.Errorf("at the screen with SSH_TTY set: %s", errOut)
	}
	refused([]string{"tok", "y"}, forged, "token", "add", "op-work")

	// Nor does a dialog that the caller has cut off.
	t.Setenv("SSH_TTY", "")
	refused([]string{"tok", "y"}, atScreen{&answers{}, confirm.ErrUnavailable}, "token", "add", "op-work")

	// Nor is a token written over one saved while the person was asked, whether it
	// is new or a replacement.
	t.Setenv("SSH_TTY", "")
	accounts := &vault.Service{Store: h.store}
	for _, others := range []string{"first", "second"} {
		meanwhile := &answers{yes: true, during: func() {
			version, err := accounts.TokenVersion(t.Context(), "raced")
			if err == nil {
				err = accounts.PutToken(t.Context(), "raced", others, version)
			}
			if err != nil {
				t.Fatal(err)
			}
		}}
		errOut := refused([]string{"mine"}, meanwhile, "token", "add", "raced")
		if !strings.Contains(errOut, "changed while you were asked") {
			t.Errorf("a token saved meanwhile: %s", errOut)
		}
		_, sec, err := h.store.Get(t.Context(), "token/raced")
		if err != nil || !strings.Contains(string(sec), others) {
			t.Errorf("stored %s, %v; want %s", sec, err, others)
		}
	}
	if err := accounts.DeleteToken(t.Context(), "raced"); err != nil {
		t.Fatal(err)
	}

	after, err := h.store.Metadata(t.Context(), "work")
	if err != nil || string(after) != string(before) {
		t.Errorf("the account changed: %s, %v", after, err)
	}
	records, err := h.store.List(context.Background())
	if err != nil || len(records) != 1 {
		t.Errorf("stored: %v, %v", records, err)
	}
	if len(denied.asked) != 3 || !denied.asked[0].Command || !denied.asked[0].Replaces {
		t.Errorf("asked: %+v", denied.asked)
	}
}

// Every command printed for a token or an account that is stored under a name
// acred refuses is one that it then takes, with the --store that reached it.
func TestCommandsPrintedForRefusedNames(t *testing.T) {
	const meta = `{"origins":["https://example.com"],"fields":["password"],"created_via":"cli","saved_at":"2026-01-02T03:04:05Z"}`
	for _, name := range []string{"-x", "tt\u202eyy"} {
		h := newHarness(t)
		put := func(item, metadata, secret string) {
			t.Helper()
			if err := h.store.Put(t.Context(), item, []byte(metadata), []byte(secret)); err != nil {
				t.Fatal(err)
			}
		}
		put("work", meta, `{"password":"","password_command":"echo pw","tokens":{"V":`+strconv.Quote(name)+`}}`)
		rm := vault.AccountCommand("acred token rm", name, " --store file")
		add := vault.AccountCommand("acred token add", name, " --store file")
		// says runs args, which must not print the refused command, and returns
		// what they print.
		says := func(code int, args ...string) string {
			t.Helper()
			_, errOut := h.run(t, code, args...)
			if strings.Contains(errOut, add) {
				t.Errorf("%q prints %q, which is refused: %s", args, add, errOut)
			}
			return errOut
		}
		fill := []string{"fill", "work", "--only", "password", "--store", "file"}

		if got := says(ExitError, fill...); !strings.Contains(got, "--token V=<name>") {
			t.Errorf("%q, not saved: %s", name, got)
		}
		put("token/"+name, `{"saved_at":"2026-01-02T03:04:05Z"}`, `{}`)
		if got := says(ExitError, fill...); !strings.Contains(got, rm) {
			t.Errorf("%q, unreadable: %s, want %q", name, got, rm)
		}
		if got := says(ExitUsage, "token", "add", "--store", "file", "--", name); !strings.Contains(got, vault.NameRule) ||
			!strings.Contains(got, rm) {
			t.Errorf("token add of %q: %s, want the rule and %q", name, got, rm)
		}
		h.prompt.answers = []string{"y"}
		h.run(t, ExitOK, bashArgs(t, rm)...)
		if out, _ := h.run(t, ExitOK, "--json", "token", "list"); out != `{"tokens":[]}`+"\n" {
			t.Errorf("after %q: %s", rm, out)
		}
	}

	h := newHarness(t)
	if _, errOut := h.run(t, ExitUsage, "token", "add", "-x"); !strings.Contains(errOut, vault.NameRule) {
		t.Errorf("token add -x: %s", errOut)
	}

	passkeyField := strings.Replace(meta, `"fields":["password"]`, `"fields":["password"],"values":{"passkey":"v"}`, 1)
	for _, name := range []string{"pk", "-pk", "p\tk"} {
		if err := h.store.Put(t.Context(), name, []byte(passkeyField), []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		_, errOut := h.run(t, ExitError, "account", "list", "--store", "file")
		rm := vault.AccountCommand("acred account rm", name, " --store file")
		if name == "p\tk" {
			if strings.Contains(errOut, "acred account") || !strings.Contains(errOut, vault.NoCommand) {
				t.Errorf("%q: %s", name, errOut)
			}
			continue
		}
		if !strings.Contains(errOut, rm) || !strings.Contains(errOut, "acred account add --store file") {
			t.Fatalf("%q: %s, want %q", name, errOut, rm)
		}
		h.prompt.answers = []string{"y"}
		h.run(t, ExitOK, bashArgs(t, rm)...)
		h.run(t, ExitOK, "account", "list")
	}
}

// atScreen is a confirmer in a session the system says is at the screen, and
// unavailable is why it cannot show its dialog, if it cannot.
type atScreen struct {
	*answers
	unavailable error
}

func (atScreen) AtScreen() bool     { return true }
func (a atScreen) Available() error { return a.unavailable }
