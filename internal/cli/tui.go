package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/tui"
	"github.com/brettinternet/acred/internal/vault"
)

// tuiGrant is the terminal UI's: a person's, which lists, fills, views, reveals,
// and changes accounts, imports, backs up, and restores them, after it has named
// what is lost. It is not
// terminalGrant, since the grant is what tells a person from a command an agent
// can run.
var tuiGrant = grant{
	name: clientTUI, list: true, fill: true, person: true, view: true, reveal: true, secretsSetting: revealKey,
	save: savePolicy{unrestricted: true}, edit: true, rename: true, remove: true, dropPasskey: true,
	backup: true, restore: true, imports: true,
}

const (
	tuiName        = "tui"
	revealFlagName = "reveal"
	revealEnv      = "ACRED_TUI_REVEAL"
)

// revealSetting is what tui.reveal says: the flag, else the variable if it is
// not empty, else the file, else confirm.
func revealSetting(ctx context.Context, cmd *urfave.Command) (string, error) {
	value, name := cmd.String(revealFlagName), "--"+revealFlagName
	if !cmd.IsSet(revealFlagName) {
		switch value, name = os.Getenv(revealEnv), revealEnv; {
		case value != "":
		case configFrom(ctx).values[revealKey] != "":
			value, name = configFrom(ctx).values[revealKey], revealKey
		default:
			return revealConfirm, nil
		}
	}
	// No message repeats the value, which may be a secret put in the wrong place.
	switch value {
	case revealConfirm, revealAllow, revealDeny:
		return value, nil
	}
	return "", &usageError{msg: name + " must be one of " +
		strings.Join([]string{revealConfirm, revealAllow, revealDeny}, ", ")}
}

func tuiCommand(deps Dependencies, out io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:  tuiName,
		Usage: "Sign in with saved accounts, see and copy their values, and change them",
		Description: `acred with no arguments does the same at a terminal. It shows the accounts and
how many open tabs of the bound browser each may be filled on. Enter opens the
selected one to show or copy its values, and u, p, and t copy its username,
password, and TOTP code from the list. f signs in with it, and F chooses what
to fill. a adds an account, e edits one, and d removes one. i reads the
export of another password manager, or a backup, and lists what it would add
and change before anything is written; b makes a backup. Where op or bw
is installed, a new account can be made from an item of 1Password or
Bitwarden. 1, 2, and 3 show the accounts, what was done with them, and what
doctor finds. Press ? in it to find a key or an action, and run it.

A password or secret field is shown or copied as tui.reveal says: confirm, the
default, asks with Touch ID each time, and refuses over SSH and wherever it
cannot ask; allow does not ask; deny refuses. --reveal sets it, or else
$ACRED_TUI_REVEAL, or else the configuration file.`,
		Flags: append(bindingFlags(), storeFlag(), &urfave.StringFlag{
			Name:  revealFlagName,
			Usage: "a password is shown or copied: confirm, allow, or deny (default: confirm) [$" + revealEnv + "]",
		}),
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
	reveal, err := revealSetting(ctx, cmd)
	if err != nil {
		return err
	}
	deps, err = deps.selectStore(ctx, cmd)
	if err != nil {
		return err
	}
	deps.codes = &codes{}
	options := tui.Options{
		Client: tuiClient{deps, binding, bindingErr, reveal},
		Store:  deps.store.Name,
		Resume: resumeArgs(cmd),
		Input:  deps.Stdin,
		Output: out,
	}
	if overSSH() {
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
	for _, name := range append([]string{storeFlagName, revealFlagName}, bindingNames.flags[:]...) {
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
	reveals    string // what tui.reveal says
}

// operations is what the terminal UI calls, with its grant.
func (c tuiClient) operations() recorded {
	g := tuiGrant
	g.secrets = c.reveals
	g.approve = func(ctx context.Context, change confirm.Change) error {
		return c.deps.ask(ctx, change, confirmTimeout)
	}
	return recorded{operations{c.deps, g}}
}

func (c tuiClient) Accounts(ctx context.Context) (vault.Listing, error) {
	listing, err := c.operations().summaries(ctx, "")
	return listing, withOSStatus(err)
}

// withOSStatus puts the macOS status of a keychain failure in its message, where
// a person can read it to look it up: the terminal UI draws no details.
func withOSStatus(err error) error {
	coded, ok := errors.AsType[*acrederr.Error](err)
	if !ok || coded.Details["os_status"] == nil {
		return err
	}
	shown := *coded
	shown.Message = fmt.Sprintf("%s (OSStatus %v)", coded.Message, coded.Details["os_status"])
	// Not twice, as when doctor reports the failed read.
	shown.Details = maps.Clone(coded.Details)
	delete(shown.Details, "os_status")
	shown.Err = err
	return &shown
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
		pages[i].URL = fill.PersonURL(pages[i].URL)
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

// Fill answers with the code, and the message and advice, that the CLI would
// print, after the name of the account where the message does not have it.
func (c tuiClient) Fill(ctx context.Context, opts fill.Options) (fill.Result, error) {
	err := c.bindingErr
	var result fill.Result
	if err == nil {
		connect := c.deps.bound(c.binding)
		if opts.Open && opts.TargetID == "" {
			connect = c.connectToOpen(opts.Alias)
		}
		result, err = c.operations().fill(ctx, connect, opts)
	}
	if err != nil {
		failure := drawable(err)
		if alias, ok := payloadOf(err).Details["alias"].(string); ok && !strings.Contains(failure.Message, strconv.Quote(alias)) {
			failure.Message = shown(alias) + ": " + failure.Message
		}
		return fill.Result{}, failure
	}
	return result, nil
}

// drawable is err with the code, and the message and advice, that the CLI would
// print.
func drawable(err error) *acrederr.Error {
	p := payloadOf(withOSStatus(err))
	return &acrederr.Error{Code: p.Code, Message: advised(p), Details: p.Details}
}

func (c tuiClient) View(ctx context.Context, alias string) ([]tui.Value, []string, error) {
	detail, err := c.operations().view(ctx, alias)
	if err != nil {
		return nil, nil, drawable(err)
	}
	values := make([]tui.Value, len(detail.Values))
	// Where the previous passwords go: under the password, or where it would be.
	under := 0
	for i, v := range detail.Values {
		values[i] = tui.Value{
			Name: v.Name, Value: v.Value, Secret: v.Secret, Command: v.Command, Asks: v.Asks, Off: v.Off,
		}
		if v.Name == vault.FieldUsername || v.Name == vault.FieldPassword {
			under = i + 1
		}
	}
	// A previous password asks, or is off, as the password would.
	withheld := c.operations().withheld() != nil
	previous := make([]tui.Value, len(detail.Previous))
	for i, replaced := range detail.Previous {
		previous[i] = tui.Value{
			Name: vault.FieldPassword, Previous: replaced, Secret: true,
			Off: withheld, Asks: !withheld && c.reveals == revealConfirm,
		}
	}
	values = slices.Insert(values, under, previous...)
	return values, detail.Tokens, nil
}

func (c tuiClient) Reveal(
	ctx context.Context, alias, field string, previous time.Time, show bool,
) (tui.Revealed, error) {
	operation := confirm.Copy
	if show {
		operation = confirm.Show
	}
	got, err := c.operations().reveal(ctx, operation, alias, field, time.Time{}, previous)
	if err != nil {
		return tui.Revealed{}, drawable(err)
	}
	return tui.Revealed{Value: got.Value, Secret: got.Secret, Until: got.Until}, nil
}

// Activity is the record, newest first.
func (c tuiClient) Activity(context.Context) ([]activity.Entry, error) {
	return c.deps.Activity.Entries()
}

func (c tuiClient) Checks(ctx context.Context, readErr error) []tui.Check {
	found := diagnose(ctx, c.deps, c.binding, c.bindingErr, readErr)
	checks := make([]tui.Check, len(found))
	for i, f := range found {
		checks[i] = tui.Check{Name: f.Name, Status: f.Status, Code: f.Code, Message: f.Message, Fix: f.Fix}
	}
	return checks
}
