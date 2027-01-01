// Package cli implements the acred command-line interface.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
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
func NewRootCommand(build BuildInfo, deps Dependencies, out, errOut io.Writer) *urfave.Command {
	versionText := formatVersion(build)

	root := &urfave.Command{
		Name:    "acred",
		Usage:   "Fill saved credentials and TOTP codes in Chrome",
		Version: versionText,
		Description: `acred keeps sign-in details for websites and types them into a browser for you
or for a coding agent, without showing the agent the password. The browser must
be a Chromium-based one, started for debugging or with the acred extension.

   acred account add    save the sign-in details for a site
   acred fill           sign in on the page that is open
   acred mcp            let an agent do the same
   acred activity       see what was signed in to and refused
   acred backup         write every account to an encrypted file
   acred import         add the logins of another password manager
   acred export         write every account for another password manager

With no arguments at a terminal, acred shows the accounts, as acred tui does.

Defaults can be set in ~/.config/acred/config.yaml, or the file $ACRED_CONFIG
names. The file store (--store file) needs a key file, named by
$ACRED_STORE_KEY_FILE; $ACRED_STORE_PATH moves its directory.`,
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
					if cmd.Args().Present() {
						return &usageError{msg: "version takes no arguments"}
					}
					if cmd.Bool("json") {
						return writeJSON(out, build)
					}
					_, err := fmt.Fprintf(out, "%s %s\n", cmd.Root().Name, versionText)
					return err
				},
			},
			accountCommand(deps, out, errOut),
			tokenCommand(deps, out, errOut),
			backupCommand(deps, out, errOut),
			restoreCommand(deps, out, errOut),
			importCommand(deps, out),
			exportCommand(deps, out),
			fillCommand(deps, out),
			mcpCommand(build, deps, errOut),
			tuiCommand(deps, out),
			activityCommand(deps, out),
			doctorCommand(deps, out),
			exampleSiteCommand(out),
			extensionCommand(out),
			nativeHostCommand(deps, out),
		},
	}
	// Help needs no configuration file, so only opening the TUI reads it.
	open := configured(func(ctx context.Context, cmd *urfave.Command) error {
		return runTUI(ctx, cmd, deps, out)
	}, false)
	root.Action = func(ctx context.Context, cmd *urfave.Command) error {
		switch {
		case cmd.Args().Present():
			return &usageError{msg: fmt.Sprintf("unknown %s command; see --help", cmd.Name)}
		case cmd.NumFlags() == 0 && deps.atTerminal(out):
			return open(ctx, cmd)
		}
		return urfave.ShowRootCommandHelp(cmd)
	}
	handleUsage(root)
	withConfig(root)
	return root
}

// handleUsage makes every command report bad input as a usageError, and gives
// each command group without one an action that refuses an unknown subcommand.
func handleUsage(cmd *urfave.Command) {
	if cmd.OnUsageError == nil {
		cmd.OnUsageError = func(_ context.Context, _ *urfave.Command, err error, _ bool) error {
			message := err.Error()
			// A stored name that starts with a hyphen is read as an option.
			takesName := cmd.ArgsUsage == "<name>" || cmd.ArgsUsage == "[name]"
			if takesName && strings.HasPrefix(message, "flag provided but not defined: ") {
				message += "; a name that starts with a hyphen goes after --"
			}
			return &usageError{msg: message}
		}
	}
	// urfave's help subcommand would swallow an argument named "help" or "h",
	// such as an alias, and report success.
	cmd.HideHelpCommand = len(cmd.Commands) == 0
	if cmd.Action == nil {
		cmd.Action = func(_ context.Context, c *urfave.Command) error {
			if c.Args().Present() {
				return &usageError{msg: fmt.Sprintf("unknown %s command; see --help", c.Name)}
			}
			return urfave.ShowSubcommandHelp(c)
		}
	}
	for _, sub := range cmd.Commands {
		handleUsage(sub)
	}
}

// Run executes acred with owned streams and returns a process exit code.
func Run(ctx context.Context, args []string, build BuildInfo, in io.Reader, out, errOut io.Writer) int {
	return RunWithDeps(ctx, args, build, DefaultDependencies(in, errOut), out, errOut)
}

// DefaultDependencies are those of the acred program.
func DefaultDependencies(in io.Reader, errOut io.Writer) Dependencies {
	return Dependencies{
		OpenStore:    vault.Open,
		OpenBrowser:  OpenBrowser,
		OpenURL:      openURL,
		ProbeBrowser: probeBrowser,
		Queue:        &totp.Queue{},
		Prompter:     &terminal{in: in, errOut: errOut},
		IsTerminal:   isTerminal,
		MCPTransport: stdioTransport(os.Stdin, os.Stdout),
		Stdin:        in,
		Confirmer:    confirm.Platform(),
		Activity:     &activity.Log{Path: activityPath()},
		Clipboard:    hostClipboard(),
	}
}

// RunWithDeps is Run with its outside dependencies supplied by the caller.
func RunWithDeps(ctx context.Context, args []string, build BuildInfo, deps Dependencies, out, errOut io.Writer) int {
	if build.Go == "" {
		build.Go = runtime.Version()
	}

	root := NewRootCommand(build, deps, out, errOut)
	err := root.Run(ctx, hostArgs(args))
	if err == nil {
		return ExitOK
	}
	// The command's own output has already said what failed.
	if errors.Is(err, errReportedUsage) {
		return ExitUsage
	}
	if errors.Is(err, errReported) {
		return ExitError
	}

	// A failure can come before parsing reaches --json.
	jsonMode := root.Bool("json")
	if !root.IsSet("json") {
		jsonMode = scanJSON(args)
	}
	// Stdout belongs to the protocol under mcp, even when it fails to start.
	return reportError(out, errOut, jsonMode && !runsMCP(args), err)
}

// reportError writes err to the caller and returns the process exit code.
func reportError(out, errOut io.Writer, jsonMode bool, err error) int {
	p := payloadOf(err)
	writeError(out, errOut, jsonMode, p)
	if p.Code == "usage" {
		return ExitUsage
	}
	return ExitError
}

// payloadOf is what a caller is told about err.
func payloadOf(err error) errorPayload {
	if ae, ok := errors.AsType[*acrederr.Error](err); ok {
		return errorPayload{Code: ae.Code, Message: ae.Error(), Details: ae.Details}
	}
	if _, ok := errors.AsType[*usageError](err); ok || isFlagError(err) || isUnknownTopic(err) {
		return errorPayload{Code: "usage", Message: err.Error()}
	}
	return errorPayload{Code: "error", Message: err.Error()}
}

// runsMCP reports whether the command line names mcp, the first word after the root flags.
func runsMCP(args []string) bool {
	for _, a := range args[min(1, len(args)):] {
		if !strings.HasPrefix(a, "-") {
			return a == "mcp"
		}
	}
	return false
}

// scanJSON reads --json from a command line that was not parsed that far. Any
// spelling before a bare "--" counts, even where a flag would take it as its value.
func scanJSON(args []string) bool {
	jsonMode := false
	for i := 1; i < len(args) && args[i] != "--"; i++ {
		if !strings.HasPrefix(args[i], "-") {
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(args[i][1:], "-"), "=")
		if name == "json" || name == "j" {
			if !hasValue {
				value = "true"
			}
			jsonMode, _ = strconv.ParseBool(value)
		}
	}
	return jsonMode
}

// isUnknownTopic reports urfave's refusal of an unknown help topic or
// completion shell, which it marks with exit status 3.
func isUnknownTopic(err error) bool {
	exit, ok := errors.AsType[urfave.ExitCoder](err)
	return ok && exit.ExitCode() == 3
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
	switch p.Code {
	case "usage", "error":
		fmt.Fprintf(errOut, "acred: %s\n", advised(p))
	default:
		fmt.Fprintf(errOut, "acred: %s (%s)\n", advised(p), p.Code)
	}
	for _, key := range slices.Sorted(maps.Keys(p.Details)) {
		if key != "advice" {
			writeDetail(errOut, key, p.Details[key])
		}
	}
}

// advised is a failure's message with its advice, which may name the options of
// a command: the popup, which has none, shows the message alone.
func advised(p errorPayload) string {
	if advice, ok := p.Details["advice"].(string); ok {
		return p.Message + "; " + advice
	}
	return p.Message
}

// writeDetail prints one recovery fact as JSON, with each element of a list,
// such as a candidate tab, on its own line. A character that would not show,
// as in the name of an account, is written as its escape.
func writeDetail(w io.Writer, key string, v any) {
	var b bytes.Buffer
	if writeJSON(&b, v) != nil {
		return
	}
	encoded := escapeHidden(bytes.TrimSpace(b.Bytes()))
	var list []json.RawMessage
	if json.Unmarshal(encoded, &list) != nil || len(list) == 0 {
		fmt.Fprintf(w, "  %s: %s\n", key, encoded)
		return
	}
	fmt.Fprintf(w, "  %s:\n", key)
	for _, item := range list {
		fmt.Fprintf(w, "    %s\n", item)
	}
}

// escapeHidden writes what encoding/json leaves as it is and would not show,
// which can only be in a string, as \uXXXX. It is the same JSON.
func escapeHidden(encoded []byte) []byte {
	if !vault.HidesCharacters(string(encoded)) {
		return encoded
	}
	var out []byte
	for _, c := range string(encoded) {
		if unicode.IsGraphic(c) {
			out = utf8.AppendRune(out, c)
			continue
		}
		for _, unit := range utf16.AppendRune(nil, c) {
			out = fmt.Appendf(out, `\u%04x`, unit)
		}
	}
	return out
}
