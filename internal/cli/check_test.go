package cli

import (
	"os"
	"testing"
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
