//go:build browser

package e2e_test

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// answerTargetID matches an answer's target ID, plain or quoted in a JSON-RPC
// message: 32 hex digits of a page or tab target, or the extension's tab ID. A
// tab ID as short as a code is not told from one.
var answerTargetID = regexp.MustCompile(`(\\?"(?:target|id)\\?":\\?")(?:[0-9A-F]{32}|[0-9]{7,15})(\\?")`)

// withoutTargetIDs returns text with its target IDs emptied: their digits can
// spell a code by chance.
func withoutTargetIDs(text string) string {
	return answerTargetID.ReplaceAllString(text, "$1$2")
}

// chromiumLogPrefix matches what Chromium puts before each message in its log:
// [process:thread:MMDD/HHMMSS.microseconds:SEVERITY:file:line]. LogMessage::Init
// in its base/logging.cc writes it, alike on macOS and Linux.
var chromiumLogPrefix = regexp.MustCompile(`(?m)^\[[1-9][0-9]*:[1-9][0-9]*:[0-9]{4}/[0-9]{6}\.[0-9]{6}:((?:INFO|WARNING|ERROR|FATAL|VERBOSE[1-9][0-9]*):[\w./+-]+:[0-9]+\] )`)

// withoutLogNumbers returns Chromium's log with the process, thread, and time
// taken out of each prefix: their digits can spell a code by chance. The rest
// stays, with every line that does not begin with a whole prefix.
func withoutLogNumbers(log string) string {
	return chromiumLogPrefix.ReplaceAllString(log, "[$1")
}

// holdsSecret reports whether text holds the password, the seed, or a code of a
// period near now.
func (e *env) holdsSecret(text string) bool {
	text = withoutTargetIDs(text)
	secrets := []string{password, seed}
	now := time.Now().Unix() / int64(period/time.Second)
	for step := now - 6; step <= now+6; step++ {
		secrets = append(secrets, e.totp.CodeAt(step))
	}
	for _, s := range secrets {
		if strings.Contains(text, s) {
			return true
		}
	}
	return false
}

// noSecrets fails the test if text holds a secret.
func (e *env) noSecrets(t *testing.T, text string) {
	t.Helper()
	if e.holdsSecret(text) {
		t.Errorf("text holds a secret:\n%s", text)
	}
}

func TestSecretCheck(t *testing.T) {
	e := newEnv(t)
	code := e.totp.Code(time.Now())
	id := "0123456789ABCD" + code + "EF0123456789"
	for _, tc := range []struct {
		text string
		leak bool
	}{
		{`{"target":"` + id + `"}`, false},
		{`{"candidates":[{"id":"` + id + `","url":"http://127.0.0.1/"}]}`, false},
		{`{"text":"{\"target\":\"` + id + `\"}"}`, false},
		{`{"target":"12` + code + `3"}`, false},
		{`{"target":"` + code + `"}`, true},
		{`{"target":"` + id + `","alias":"` + code + `"}`, true},
		{`{"url":"http://127.0.0.1/` + id + `"}`, true},
		{`{"message":"code ` + code + `"}`, true},
	} {
		if got := e.holdsSecret(tc.text); got != tc.leak {
			t.Errorf("holdsSecret(%s) = %v, want %v", tc.text, got, tc.leak)
		}
	}

	// Every one of these lines holds the digits of a code. Only those that
	// Chromium's own prefix holds are no leak.
	const source = "ERROR:ui/display/mac/cv_display_link_mac.mm:221] "
	for _, tc := range []struct {
		line string
		leak bool
	}{
		{"[36450:5" + code + "9:0101/120610.288659:" + source + "failed", false},
		{"[1" + code + ":537129579:0101/120610.288659:" + source + "failed", false},
		{"[36450:537129579:0101/" + code + ".288659:" + source + "failed", false},
		{"[36450:537129579:0101/120610." + code + ":" + source + "failed", false},
		{"[2110:2110:0101/210644." + code + ":INFO:CONSOLE:1] \"hello\"", false},
		{"[2110:2110:0101/210644." + code + ":VERBOSE1:dbus/bus.cc:405] failed", false},
		// In the message, whoever wrote it.
		{"[36450:537129579:0101/120610.288659:" + source + code, true},
		{"[2110:2110:0101/210644.958014:INFO:CONSOLE:1] \"" + code + "\"", true},
		{"[36450:5" + code + "9:0101/120610.288659:" + source + "code " + code, true},
		// On a line of its own, as the host writes.
		{"acred: code " + code, true},
		{"[36450:537129579:0101/120610.288659:" + source + "failed\n" + code, true},
		// In what only resembles a prefix.
		{"[36450:5" + code + "9] failed", true},
		{"[36450:5" + code + "9:" + source + "failed", true},
		{"[36450:537129579:0101/120610." + code + "1:" + source + "failed", true},
		{"[36450:537129579:0101/120610." + code + ":NOTE:dbus/bus.cc:405] failed", true},
		{"[36450:537129579:0101/120610." + code + ":ERROR] failed", true},
		{"acred: [36450:5" + code + "9:0101/120610.288659:" + source + "failed", true},
	} {
		if !e.holdsSecret(tc.line) {
			t.Errorf("holdsSecret(%s) = false, want true", tc.line)
		}
		if got := e.holdsSecret(withoutLogNumbers(tc.line)); got != tc.leak {
			t.Errorf("without log numbers, holdsSecret(%s) = %v, want %v", tc.line, got, tc.leak)
		}
	}

	// The thread number in this line, which failed a test, holds the code of 40
	// seconds earlier.
	line := "[36450:537129579:0101/120610.288659:" + source + "CVDisplayLinkCreateWithCGDisplay failed. CVReturn: -6670"
	earlier := e.totp.Code(time.Date(2027, 1, 1, 19, 5, 30, 0, time.UTC))
	if !strings.Contains(line, earlier) || strings.Contains(withoutLogNumbers(line), earlier) {
		t.Errorf("code %s: want it in the line and not in %q", earlier, withoutLogNumbers(line))
	}
}
