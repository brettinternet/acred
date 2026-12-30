package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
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
