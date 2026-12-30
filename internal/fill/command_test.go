package fill

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// commands saves an account of commands (and literals where a command is empty)
// under the alias "cmd".
func (fx *fixture) commands(t *testing.T, username, password, code string) {
	t.Helper()
	a := vault.Account{
		Alias: "cmd", Origins: []string{"https://example.com"}, CreatedVia: vault.CreatedViaCLI,
		UsernameCommand: username, PasswordCommand: password, TOTPCommand: code,
	}
	if username == "" {
		a.Username = "literal-user"
	}
	if password == "" {
		a.Password = testPassword
	}
	if err := fx.filler.Accounts.Save(t.Context(), a, false); err != nil {
		t.Fatal(err)
	}
}

// ran returns a shell command that records that it ran in file, then runs then.
func ran(file, then string) string { return "touch '" + file + "'; " + then }

func exists(file string) bool {
	_, err := os.Stat(file)
	return err == nil
}

func TestCommandsFillOnlyTheirFields(t *testing.T) {
	t.Setenv("ACRED_TEST_VALUE", "from-env")
	marker := filepath.Join(t.TempDir(), "password-ran")

	// A literal username beside a password command, and the reverse.
	fx := newFixture(t)
	fx.commands(t, "", `printf 'pw-%s\r\n' "$ACRED_TEST_VALUE"`, "")
	if _, err := fx.filler.Login(t.Context(), "cmd", Options{}); err != nil {
		t.Fatal(err)
	}
	if got := fx.browser.filled; got.Username != "literal-user" || got.Password != "pw-from-env" {
		t.Fatalf("filled %q %q", got.Username, got.Password)
	}
	// Only the one trailing newline goes.
	fx.commands(t, `printf ' user \n\n'`, "", "")
	if _, err := fx.filler.Login(t.Context(), "cmd", Options{}); err != nil {
		t.Fatal(err)
	}
	if got := fx.browser.filled; got.Username != " user \n" || got.Password != testPassword {
		t.Fatalf("filled %q %q", got.Username, got.Password)
	}

	// An identifier-first page leaves the password command alone.
	fx.commands(t, "echo ann", ran(marker, "echo pw"), "")
	fx.browser.steps["detect"] = step{reply: scriptReply{Filled: []string{"username"}}}
	if _, err := fx.filler.Login(t.Context(), "cmd", Options{}); err != nil {
		t.Fatal(err)
	}
	if exists(marker) || fx.browser.filled.Username != "ann" || fx.browser.filled.Password != "" {
		t.Fatalf("ran=%t filled %q %q", exists(marker), fx.browser.filled.Username, fx.browser.filled.Password)
	}
}

func TestRefusalsRunNoCommand(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	for op, reply := range map[string]scriptReply{
		"origin": {Origin: "https://evil.example"},
		"detect": {Code: acrederr.NoSubmitControl}, // also how a missing field is refused
	} {
		fx := newFixture(t)
		fx.commands(t, ran(marker, "echo ann"), ran(marker, "echo pw"), "")
		fx.browser.steps[op] = step{reply: reply}
		if _, err := fx.filler.Login(t.Context(), "cmd", Options{Submit: true, TargetID: "P1"}); err == nil || exists(marker) {
			t.Fatalf("%s refusal: err=%v ran=%t", op, err, exists(marker))
		}
	}
}

func TestCommandStdinIsEmpty(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	_, _ = w.WriteString("protocol\n")
	_ = w.Close()
	stdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = stdin }()

	got, err := vault.RunCommand(t.Context(), "password", `read -r line; test -z "$line" && echo empty`)
	if err != nil || got != "empty" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestCommandFailureReportsExitStatusAlone(t *testing.T) {
	const leak = "leaked-output"
	for command, status := range map[string]string{
		"echo " + leak + "; echo " + leak + " >&2; exit 3": "exit status 3",
		"echo " + leak + " >&2":                            "exit status 0 with no output",
		"echo":                                             "exit status 0 with no output",
		"echo " + leak + "; kill -TERM $$":                 "signal: terminated",
		"acred-no-such-command-" + leak:                    "exit status 127",
	} {
		fx := newFixture(t)
		fx.commands(t, "", command, "")
		result, err := fx.filler.Login(t.Context(), "cmd", Options{Submit: true})
		e := wantError(t, err, acrederr.SourceFailed)
		if e.Details["status"] != status {
			t.Errorf("status = %v, want %q", e.Details["status"], status)
		}
		if out := fmt.Sprintf("%+v %v %v %v", result, e.Message, e.Details, e.Err); strings.Contains(out, leak) {
			t.Errorf("leaked: %s", out)
		}
		if fx.browser.ops[len(fx.browser.ops)-1] != "detect" {
			t.Errorf("ops = %v", fx.browser.ops)
		}
	}
}

// Cancelling kills what the shell started, not only the shell.
func TestCommandCancel(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "survived")
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := vault.RunCommand(ctx, "password", "(sleep 0.5; touch '"+marker+"') | cat")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}
	time.Sleep(700 * time.Millisecond)
	if exists(marker) {
		t.Fatal("a child of the command outlived it")
	}
}

func TestTOTPCommandWaitsItsTurn(t *testing.T) {
	fx := newFixture(t)
	fx.browser.steps["detect"] = step{reply: scriptReply{Filled: []string{"totp"}}}
	marker := filepath.Join(t.TempDir(), "ran")
	// Fails unless a step is already reserved.
	fx.commands(t, "", "", ran(marker, "test -d '"+fx.cache+"/acred/totp' && echo 123456"))

	// A second before the next step, so the fill has to wait for it.
	fx.filler.Queue = &totp.Queue{CacheDir: fx.cache, Now: func() time.Time { return time.Unix(2_999_999, 0) }}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := fx.filler.TOTP(ctx, "cmd", Options{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}
	if !fx.reserved(t) || exists(marker) {
		t.Fatalf("reserved=%t ran=%t before the step began", fx.reserved(t), exists(marker))
	}

	// At the start of a free step there is nothing to wait for.
	fx.filler.Queue.Now = func() time.Time { return time.Unix(3_000_030, 0) }
	if _, err := fx.filler.TOTP(t.Context(), "cmd", Options{}); err != nil {
		t.Fatal(err)
	}
	if fx.browser.code != "123456" {
		t.Fatalf("code = %q", fx.browser.code)
	}
}

func TestTOTPCommandOutputMustBeACode(t *testing.T) {
	for _, command := range []string{
		"echo 71829", "echo 7182930", "echo 71829x", "echo ' 718293'", `printf '718293\n\n'`, `printf '718293\n718293\n'`,
	} {
		fx := newFixture(t)
		fx.browser.steps["detect"] = step{reply: scriptReply{Filled: []string{"totp"}}}
		fx.commands(t, "", "", command)
		result, err := fx.filler.TOTP(t.Context(), "cmd", Options{Submit: true})
		e := wantError(t, err, acrederr.SourceFailed)
		if out := fmt.Sprintf("%+v %v %v %v", result, e.Message, e.Details, e.Err); strings.Contains(out, "7182") {
			t.Errorf("%s: leaked: %s", command, out)
		}
		if slices.Contains(fx.browser.ops, "fill") {
			t.Errorf("%s: ops = %v", command, fx.browser.ops)
		}
	}
}

// Over the limit, the command is killed at once rather than read to its end.
func TestCommandOutputLimit(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "survived")
	for _, command := range []string{
		// Ignoring SIGPIPE, so that only a kill stops it.
		"trap '' PIPE; while :; do echo leaked-output 2>/dev/null; done",
		// A writer left behind by a shell that exited.
		"(sleep 0.1; head -c 100000 /dev/zero; sleep 0.5; touch '" + marker + "') &",
	} {
		start := time.Now()
		got, err := vault.RunCommand(t.Context(), "password", command)
		e := wantError(t, err, acrederr.SourceFailed)
		if got != "" || e.Details["status"] != "output over 64 KiB" || time.Since(start) > 5*time.Second {
			t.Errorf("%s: got %d bytes, %v after %s", command, len(got), e.Details, time.Since(start))
		}
	}
	time.Sleep(700 * time.Millisecond)
	if exists(marker) {
		t.Fatal("a child of the command outlived it")
	}
}
