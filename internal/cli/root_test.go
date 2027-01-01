package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
)

func TestVersionCommands(t *testing.T) {
	t.Parallel()

	build := BuildInfo{
		Version:   "0.1.0",
		Commit:    "0123456789abcdef0123456789abcdef01234567",
		BuildTime: "2026-12-30T11:00:00Z",
	}
	want := "acred 0.1.0 (0123456, built 2026-12-30T11:00:00Z)\n"

	for _, args := range [][]string{
		{"acred", "--version"},
		{"acred", "version"},
	} {
		var out, errOut bytes.Buffer
		code := Run(context.Background(), args, build, nil, &out, &errOut)
		if code != ExitOK {
			t.Fatalf("%v: exit=%d stderr=%q", args, code, errOut.String())
		}
		if out.String() != want {
			t.Fatalf("%v: got %q, want %q", args, out.String(), want)
		}
	}
}

func TestHyphenNameHint(t *testing.T) {
	t.Parallel()

	const hint = "a name that starts with a hyphen goes after --"
	for args, want := range map[string]bool{
		"account rm -x":                 true,
		"account edit -x --agents=deny": true,
		"account check -x":              true,
		"token remove -x":               true,
		"fill -x":                       true,
		"account list -x":               false,
		// A save takes no such name, so these say the rule instead.
		"account add -x": false,
		"token add -x":   false,
	} {
		var out, errOut bytes.Buffer
		argv := append([]string{"acred"}, strings.Fields(args)...)
		code := Run(context.Background(), argv, BuildInfo{}, nil, &out, &errOut)
		if code != ExitUsage || strings.Contains(errOut.String(), hint) != want {
			t.Errorf("%s: exit=%d stderr=%q, want hint %t", args, code, errOut.String(), want)
		}
	}
}

func TestVersionJSON(t *testing.T) {
	t.Parallel()

	build := BuildInfo{
		Version:   "0.1.0",
		Commit:    "0123456",
		BuildTime: "2026-12-30T11:00:00Z",
	}
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"acred", "--json", "version"}, build, nil, &out, &errOut)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%q", code, errOut.String())
	}

	var got BuildInfo
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal %q: %v", out.String(), err)
	}
	if got.Version != build.Version || got.Commit != build.Commit || got.BuildTime != build.BuildTime || got.Go == "" {
		t.Fatalf("unexpected build info: %+v", got)
	}
}

func TestUsageErrorsReturnExit2(t *testing.T) {
	t.Parallel()

	build := BuildInfo{Version: "dev", Commit: "unknown", BuildTime: "unknown"}

	t.Run("unknown flag human", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := Run(context.Background(), []string{"acred", "--bogus"}, build, nil, &out, &errOut)
		if code != ExitUsage {
			t.Fatalf("exit=%d, want %d", code, ExitUsage)
		}
		if !strings.Contains(errOut.String(), "bogus") {
			t.Fatalf("expected flag name in stderr, got %q", errOut.String())
		}
	})

	t.Run("unknown flag json", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := Run(context.Background(), []string{"acred", "--json", "--bogus"}, build, nil, &out, &errOut)
		if code != ExitUsage {
			t.Fatalf("exit=%d, want %d", code, ExitUsage)
		}
		var env errorEnvelope
		if err := json.Unmarshal(out.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal %q: %v", out.String(), err)
		}
		if env.Error.Code != "usage" || !strings.Contains(env.Error.Message, "bogus") {
			t.Fatalf("unexpected json error: %+v", env)
		}
	})

	t.Run("unexpected version arg", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := Run(context.Background(), []string{"acred", "version", "extra"}, build, nil, &out, &errOut)
		if code != ExitUsage {
			t.Fatalf("exit=%d, want %d", code, ExitUsage)
		}
	})
}

func TestReportAcredError(t *testing.T) {
	t.Parallel()

	tabs := &acrederr.Error{
		Code:    acrederr.AmbiguousTab,
		Message: "two tabs are on https://github.com; pass a target ID",
		Details: map[string]any{"candidates": []string{"A1", "B2"}},
		Err:     errors.New("internal: cdp target list"),
	}
	bare := &acrederr.Error{Code: acrederr.UnknownAccount, Message: `no account "gh"`}

	tests := []struct {
		name string
		err  error
		want string
	}{
		{"details", fmt.Errorf("fill: %w", tabs), `{"error":{"code":"ambiguous_tab","message":"two tabs are on https://github.com; pass a target ID","details":{"candidates":["A1","B2"]}}}` + "\n"},
		{"no details", bare, `{"error":{"code":"unknown_account","message":"no account \"gh\""}}` + "\n"},
		{"empty details", &acrederr.Error{Code: acrederr.NoValue, Message: "m", Details: map[string]any{}}, `{"error":{"code":"no_value","message":"m"}}` + "\n"},
	}
	for _, tc := range tests {
		var out, errOut bytes.Buffer
		if code := reportError(&out, &errOut, true, tc.err); code != ExitError {
			t.Errorf("%s: exit=%d, want %d", tc.name, code, ExitError)
		}
		if out.String() != tc.want || errOut.Len() != 0 {
			t.Errorf("%s: stdout=%q stderr=%q, want stdout %q", tc.name, out.String(), errOut.String(), tc.want)
		}
	}

	var out, errOut bytes.Buffer
	if code := reportError(&out, &errOut, false, fmt.Errorf("fill: %w", tabs)); code != ExitError {
		t.Fatalf("human: exit=%d, want %d", code, ExitError)
	}
	if want := "acred: " + tabs.Message + " (ambiguous_tab)\n  candidates:\n    \"A1\"\n    \"B2\"\n"; errOut.String() != want || out.Len() != 0 {
		t.Fatalf("human: stdout=%q stderr=%q, want stderr %q", out.String(), errOut.String(), want)
	}
}
