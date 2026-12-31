package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/tui"
	"github.com/brettinternet/acred/internal/vault"
)

// tuiGrant is the terminal UI's: a person's, which lists and fills. It is not
// terminalGrant, since the grant is what tells a person from a command an agent
// can run.
var tuiGrant = grant{list: true, fill: true, person: true}

const tuiName = "tui"

func tuiCommand(deps Dependencies, out io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:  tuiName,
		Usage: "Sign in with a saved account, and see the open tabs and what doctor finds, in the terminal",
		Description: `acred with no arguments does the same at a terminal. It shows the accounts and
how many open tabs of the bound browser each may be filled on. Enter signs in
with the selected one, and F chooses what to fill. It changes no account.
Press ? in it for the keys.`,
		Flags: append(bindingFlags(), storeFlag()),
		Action: func(ctx context.Context, cmd *urfave.Command) error {
			if cmd.Args().Present() {
				return &usageError{msg: "tui takes no arguments"}
			}
			if cmd.Bool("json") {
				return &usageError{msg: "tui does not take --json"}
			}
			if !deps.atTerminal(out) {
				return &usageError{msg: "tui needs a terminal, and stdin or stdout is not one"}
			}
			return runTUI(ctx, cmd, deps, out)
		},
	}
}

// atTerminal reports that stdin and out are both terminals.
func (d Dependencies) atTerminal(out io.Writer) bool {
	return d.Prompter.Terminal() && d.IsTerminal != nil && d.IsTerminal(out)
}

func runTUI(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	// A binding refused with a code is shown in the TUI, as doctor reports it.
	binding, bindingErr := resolveBinding(ctx, cmd)
	if bindingErr != nil && acrederr.CodeOf(bindingErr) == "" {
		return bindingErr
	}
	deps, err := deps.selectStore(ctx, cmd)
	if err != nil {
		return err
	}
	options := tui.Options{
		Client: tuiClient{deps, binding, bindingErr},
		Store:  deps.store.Name,
		Resume: resumeArgs(cmd),
		Input:  deps.Stdin,
		Output: out,
	}
	if os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		options.SSHHost, _ = os.Hostname()
		options.SSHHost, _, _ = strings.Cut(options.SSHHost, ".")
	}
	options.Dir, _ = os.Getwd()
	return tui.Run(ctx, options)
}

// resumeArgs is the command line that reopens this TUI: the program, and the
// flags it was given. A bare name stays bare, so that it survives an upgrade; a
// relative path does not survive a change of directory.
func resumeArgs(cmd *urfave.Command) []string {
	exe := os.Args[0]
	if strings.ContainsRune(exe, filepath.Separator) {
		if abs, err := filepath.Abs(exe); err == nil {
			exe = abs
		}
	}
	args := []string{exe, tuiName}
	for _, name := range append([]string{storeFlagName}, bindingNames.flags[:]...) {
		if cmd.IsSet(name) {
			args = append(args, "--"+name, cmd.String(name))
		}
	}
	return args
}

// tuiClient is the terminal UI's adapter over the operations.
type tuiClient struct {
	deps       Dependencies
	binding    Binding
	bindingErr error
}

func (c tuiClient) Accounts(ctx context.Context) ([]vault.AccountSummary, error) {
	return operations{c.deps, tuiGrant}.summaries(ctx, "")
}

// Tabs asks the browser as doctor does, which writes nothing. No full URL, and
// no text of a failed connection, reaches the TUI.
func (c tuiClient) Tabs(ctx context.Context) (tui.Browser, error) {
	var none tui.Browser
	if c.bindingErr != nil {
		return none, c.bindingErr
	}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	browser, err := c.deps.ProbeBrowser(ctx, c.binding)
	var pages []fill.Page
	if err == nil {
		defer func() { _ = browser.Close() }()
		pages, err = browser.Pages(ctx)
	}
	if err != nil {
		if c.binding.Extension != "" {
			return none, extension.Unavailable(c.binding.Extension, err, "nothing answers")
		}
		return none, c.binding.Unavailable(err, "the browser does not answer")
	}
	for i := range pages {
		pages[i].URL = fill.RedactURL(pages[i].URL)
	}
	found := tui.Browser{Name: "browser", Pages: pages}
	// A busy browser can fail this, which says nothing against its tabs.
	if raw, err := browser.Product(ctx); err == nil {
		if product := productShape.FindStringSubmatch(raw); product != nil {
			version, _, _ := strings.Cut(product[2], ".")
			found.Name = product[1] + " " + version
		}
	}
	return found, nil
}

// Fill answers with the code and message the CLI would print.
func (c tuiClient) Fill(ctx context.Context, opts fill.Options) (fill.Result, error) {
	err := c.bindingErr
	var result fill.Result
	if err == nil {
		result, err = operations{c.deps, tuiGrant}.fill(ctx, c.deps.bound(c.binding), opts)
	}
	if err != nil {
		p := payloadOf(err)
		return fill.Result{}, &acrederr.Error{Code: p.Code, Message: p.Message, Details: p.Details}
	}
	return result, nil
}

func (c tuiClient) Checks(ctx context.Context, readErr error) []tui.Check {
	found := diagnose(ctx, c.deps, c.binding, c.bindingErr, readErr)
	checks := make([]tui.Check, len(found))
	for i, f := range found {
		checks[i] = tui.Check{Name: f.Name, Status: f.Status, Code: f.Code, Message: f.Message, Fix: f.Fix}
	}
	return checks
}
