package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

func TestAccountCheck(t *testing.T) {
	h := newHarness(t)
	h.approveSaves()
	add := func(alias string, flags ...string) {
		t.Helper()
		// Skip whatever is not a command.
		h.prompt.answers = []string{"", "", ""}
		h.run(t, ExitOK, append([]string{"account", "add", alias, "--site", "https://example.com"}, flags...)...)
	}
	// h.run fails the test if testPassword or testSeed, which these commands
	// print, is in any output.
	add("good",
		"--username-command", "echo "+testPassword,
		"--password-command", "echo "+testPassword+"; echo "+testSeed+" >&2",
		"--totp-command", "echo 012345")

	out, _ := h.run(t, ExitOK, "--json", "account", "check")
	if want := `{"checks":[{"alias":"good","field":"username","status":"ok"},` +
		`{"alias":"good","field":"password","status":"ok"},` +
		`{"alias":"good","field":"totp","status":"ok"}]}` + "\n"; out != want {
		t.Fatalf("check = %q, want %q", out, want)
	}

	add("bad",
		"--username-command", "true",
		"--password-command", "echo "+testPassword+"; echo "+testSeed+" >&2; exit 3",
		"--totp-command", "echo "+testSeed)
	add("slow", "--password-command", "echo "+testPassword+"; sleep 60")
	h.add(t, "stored", "https://example.com", testSeed)

	out, errOut := h.run(t, ExitError, "--json", "account", "check")
	if want := `{"checks":[{"alias":"bad","field":"username","status":"exit status 0 with no output"},` +
		`{"alias":"bad","field":"password","status":"exit status 3"},` +
		`{"alias":"bad","field":"totp","status":"exit status 0 with output that is not a 6-digit code"},` +
		`{"alias":"good","field":"username","status":"ok"},` +
		`{"alias":"good","field":"password","status":"ok"},` +
		`{"alias":"good","field":"totp","status":"ok"},` +
		`{"alias":"slow","field":"password","status":"timed out after 10s"}]}` + "\n"; out != want || errOut != "" {
		t.Fatalf("check = %q, want %q; stderr=%q", out, want, errOut)
	}
	out, _ = h.run(t, ExitOK, "account", "check", "good")
	if want := "NAME  FIELD     STATUS\ngood  username  ok\ngood  password  ok\ngood  totp      ok\n"; out != want {
		t.Fatalf("check good = %q, want %q", out, want)
	}
	if out, _ = h.run(t, ExitOK, "--json", "account", "check", "stored"); out != `{"checks":[]}`+"\n" {
		t.Fatalf("check of an account with no command = %q", out)
	}
	h.run(t, ExitError, "account", "check", testPassword) // an unknown name is not repeated

	// A check reserves no step of the queue.
	if entries, err := os.ReadDir(h.deps.Queue.CacheDir); err != nil || len(entries) != 0 {
		t.Fatalf("queue directory = %v, %v", entries, err)
	}

	h.prompt.noTerminal = true
	h.run(t, ExitUsage, "account", "check")
}

// A name that an earlier build, or something else, stored with a direction mark
// is printed raw nowhere in text, and --json gives it as it is.
func TestHiddenNameIsPrintedEscaped(t *testing.T) {
	h := newHarness(t)
	h.approveSaves()
	const name, quoted = "git\u202ehub", `"git\u202ehub"`
	h.prompt.answers = []string{"", "", ""}
	h.run(t, ExitOK, "account", "add", "github", "--site", "https://github.com", "--password-command", "echo made-up")
	h.run(t, ExitOK, "account", "edit", "github", "--site", "https://github.com", "--match", "host")
	meta, secret, err := h.store.Get(t.Context(), "github")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.store.Put(t.Context(), name, meta, secret); err != nil {
		t.Fatal(err)
	}
	if err := h.store.Delete(t.Context(), "github"); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"account", "list"}, {"account", "check"}} {
		if out, _ := h.run(t, ExitOK, args...); !strings.Contains(out, quoted) || strings.Contains(out, name) {
			t.Errorf("%v = %q, want the name quoted", args, out)
		}
		if out, _ := h.run(t, ExitOK, append([]string{"--json"}, args...)...); !strings.Contains(out, name) {
			t.Errorf("--json %v = %q, want the name as it is", args, out)
		}
	}
	// The details of a failure, and a command in its advice.
	h.browser.pages = []fill.Page{{ID: "P1", URL: "https://gist.github.com/login"}}
	h.browser.origin = "https://gist.github.com"
	_, errOut := h.run(t, ExitError, "fill", name, "--target", "P1")
	if !strings.Contains(errOut, `alias: `+quoted) || strings.Contains(errOut, name) {
		t.Errorf("fill = %q, want the name escaped", errOut)
	}
	if !strings.Contains(errOut, vault.AccountCommand("acred account edit", name, " --name ")) {
		t.Errorf("fill = %q, want advice that names the account", errOut)
	}
}
