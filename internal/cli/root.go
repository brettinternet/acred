// Package cli implements the acred command-line interface.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"

	"github.com/brettinternet/acred/internal/acrederr"
	urfave "github.com/urfave/cli/v3"
)

const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

func init() {
	urfave.VersionPrinter = func(cmd *urfave.Command) {
		fmt.Fprintf(cmd.Writer, "%s %s\n", cmd.Name, cmd.Version)
	}
}

// BuildInfo describes the compiled binary.
type BuildInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	Go        string `json:"go"`
	BuildTime string `json:"build_time"`
}

type usageError struct {
	msg string
}

func (e *usageError) Error() string { return e.msg }

type errorEnvelope struct {
	Error errorPayload `json:"error"`
}

type errorPayload struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func formatVersion(build BuildInfo) string {
	commit := build.Commit
	if len(commit) > 7 {
		commit = commit[:7]
	}
	return fmt.Sprintf("%s (%s, built %s)", build.Version, commit, build.BuildTime)
}

// NewRootCommand builds a fresh acred command tree.
func NewRootCommand(build BuildInfo, out, errOut io.Writer) *urfave.Command {
	versionText := formatVersion(build)

	return &urfave.Command{
		Name:                  "acred",
		Usage:                 "Fill saved credentials and TOTP codes in Chrome over CDP",
		Version:               versionText,
		Writer:                out,
		ErrWriter:             errOut,
		EnableShellCompletion: true,
		ExitErrHandler:        func(context.Context, *urfave.Command, error) {},
		Flags: []urfave.Flag{
			&urfave.BoolFlag{
				Name:    "json",
				Aliases: []string{"j"},
				Usage:   "Print structured JSON instead of human output",
			},
		},
		Commands: []*urfave.Command{
			{
				Name:  "version",
				Usage: "Print version and build information",
				Action: func(_ context.Context, cmd *urfave.Command) error {
					if cmd.Args().Len() > 0 {
						return &usageError{msg: fmt.Sprintf("unexpected argument %q", cmd.Args().First())}
					}
					if cmd.Bool("json") {
						return writeJSON(out, build)
					}
					_, err := fmt.Fprintf(out, "%s %s\n", cmd.Root().Name, versionText)
					return err
				},
			},
		},
		OnUsageError: func(_ context.Context, _ *urfave.Command, err error, _ bool) error {
			return &usageError{msg: err.Error()}
		},
	}
}

// Run executes acred with owned streams and returns a process exit code.
func Run(ctx context.Context, args []string, build BuildInfo, _ io.Reader, out, errOut io.Writer) int {
	if build.Go == "" {
		build.Go = runtime.Version()
	}

	root := NewRootCommand(build, out, errOut)
	err := root.Run(ctx, args)
	if err == nil {
		return ExitOK
	}

	return reportError(out, errOut, wantsJSON(args), err)
}

// reportError writes err to the caller and returns the process exit code.
func reportError(out, errOut io.Writer, jsonMode bool, err error) int {
	if ae, ok := errors.AsType[*acrederr.Error](err); ok {
		writeError(out, errOut, jsonMode, errorPayload{Code: ae.Code, Message: ae.Error(), Details: ae.Details})
		return ExitError
	}

	if _, ok := errors.AsType[*usageError](err); ok || isFlagError(err) {
		writeError(out, errOut, jsonMode, errorPayload{Code: "usage", Message: err.Error()})
		return ExitUsage
	}

	writeError(out, errOut, jsonMode, errorPayload{Code: "error", Message: err.Error()})
	return ExitError
}

func wantsJSON(args []string) bool {
	if len(args) <= 1 {
		return false
	}
	return slices.Contains(args[1:], "--json") || slices.Contains(args[1:], "-j")
}

func isFlagError(err error) bool {
	msg := err.Error()
	return strings.HasPrefix(msg, "flag provided but not defined:") ||
		strings.HasPrefix(msg, "flag needs an argument:") ||
		strings.HasPrefix(msg, "invalid value ")
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func writeError(out, errOut io.Writer, jsonMode bool, p errorPayload) {
	if jsonMode {
		_ = writeJSON(out, errorEnvelope{Error: p})
		return
	}
	fmt.Fprintf(errOut, "acred: %s\n", p.Message)
}
