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
}
