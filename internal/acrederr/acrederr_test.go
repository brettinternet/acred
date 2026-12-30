package acrederr

import (
	"errors"
	"fmt"
	"testing"
)

func TestCodeOf(t *testing.T) {
	t.Parallel()

	cause := errors.New("dial tcp 127.0.0.1:9222: connection refused")
	e := &Error{Code: BrowserUnavailable, Message: "start Chrome with --remote-debugging-port", Err: cause}
	wrapped := fmt.Errorf("fill: %w", e)

	tests := []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, ""},
		{"plain", cause, ""},
		{"direct", e, BrowserUnavailable},
		{"wrapped", wrapped, BrowserUnavailable},
	}
	for _, tc := range tests {
		if got := CodeOf(tc.err); got != tc.want {
			t.Errorf("%s: CodeOf = %q, want %q", tc.name, got, tc.want)
		}
		if tc.want != "" && !IsCode(tc.err, tc.want) {
			t.Errorf("%s: IsCode(%q) = false", tc.name, tc.want)
		}
		if IsCode(tc.err, "") || IsCode(tc.err, NoMatchingTab) {
			t.Errorf("%s: IsCode matched the wrong code", tc.name)
		}
	}

	if !errors.Is(wrapped, cause) {
		t.Error("Unwrap does not reach the cause")
	}
	if got := e.Error(); got != e.Message {
		t.Errorf("Error() = %q, want only the message", got)
	}
}
