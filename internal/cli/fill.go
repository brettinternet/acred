package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/activity"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

const connectTimeout = 5 * time.Second

// Browser is an open connection to the bound browser.
type Browser interface {
	fill.Browser
	io.Closer
}

// Dependencies is what the commands reach outside the process through.
type Dependencies struct {
	OpenStore func(vault.Options) (vault.Store, error)
	// store is the one the command line selected; see selectStore.
	store storeSelection
	// reach is what an acred command must add to reach that store, for remedies.
	reach string
	// OpenBrowser connects to the bound browser.
	OpenBrowser func(ctx context.Context, binding Binding) (Browser, error)
	// OpenURL opens a page in the default browser. Nil opens none.
	OpenURL func(ctx context.Context, address string) error
	// ProbeBrowser connects to the bound browser for doctor, writing nothing.
	ProbeBrowser func(ctx context.Context, binding Binding) (ProbedBrowser, error)
	Queue        *totp.Queue
	Prompter     Prompter
	// IsTerminal reports whether output goes to a terminal. Nil means it does not.
	IsTerminal func(io.Writer) bool
	// MCPTransport carries the mcp command's protocol.
	MCPTransport mcp.Transport
	// Stdin carries the native-host command's protocol.
	Stdin io.Reader
	// Confirmer asks the person about a change, an agent's use of an account, or
	// the terminal UI showing a secret. Nil where there is no way to ask.
	Confirmer confirm.Confirmer
	// Activity records what clients did, for the person. Nil records nothing.
	Activity *activity.Log
	// seen is told of each stored account that a read showed, for the record.
	seen func(alias string, origins []string)
	// codes keeps the TOTP codes handed out to a person. Nil keeps none.
	codes *codes
	// Clipboard is where the extension's host copies a secret. Nil where it
	// cannot.
	Clipboard Clipboard
	// copies is the host's use of Clipboard.
	copies *hostCopies
}

func (d Dependencies) accounts() (*vault.Service, error) {
	store, err := d.OpenStore(d.store.Options)
	if err != nil {
		return nil, err
	}
	return &vault.Service{Store: store, Reach: d.reach, Seen: d.seen}, nil
}

func fillCommand(deps Dependencies, out io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:      "fill",
		Usage:     "Fill a saved account into the browser",
		ArgsUsage: "[name]",
		Description: `Without --only, a fill signs in: it fills the sign-in fields the page shows
(username, password, TOTP code, and the account's further fields) and
submits. It follows the sign-in through the pages after it, giving a password
or a code at most once. With --only it fills exactly the fields listed and does
not submit, and a fill with --only or --no-submit fills one page. --submit and
--no-submit override either default. A fill that succeeds without submitting
leaves its values in the page.
Without a name, exactly one open tab (or the --target one) must be on a
site of exactly one saved account.

To register, list new-password: it writes the account's password into the new
password field and its confirmation, which signing in never does.

To add a passkey that acred keeps, sign in yourself, then list new-passkey
alone, press the site's button for adding a passkey, and run the same command
again. acred makes the private key, saves it in the account, and answers the
page. It tells the site that a user was present, and verified where the site
requires it, although nobody is there at that moment: adding the passkey is
your consent. It asks before it replaces one.

To sign in with that passkey, list passkey alone, press the site's passkey
button, and run the same command again. acred signs the site's request, tells it
the same of you, and keeps the private key.

acred fill is an agent's fill, also when you type it. An account set to deny with
acred account edit --agents is refused, and one set to confirm takes your
approval, outside the terminal.

   acred fill                                    sign in, page by page
   acred fill github                             the same, naming the account
   acred fill github --only password --submit    confirm the password
   acred fill github --only username,password    fill two fields of a larger form
   acred fill aws --only account                 fill a further field
   acred fill dev-user --only username,new-password --submit    register
   acred fill github --only new-passkey          add a passkey; run it twice
   acred fill github --only passkey              sign in with it; run it twice

Defaults for the browser and the secret store can be set in the configuration
file, ~/.config/acred/config.yaml.`,
		Flags: append(append(bindingFlags(), storeFlag()),
			&urfave.StringSliceFlag{Name: "only", Usage: "fill only these fields: " + strings.Join(fill.OnlyNames(), ", ") + ", or further fields (repeatable)"},
			&urfave.StringFlag{Name: "target", Usage: "page or tab target ID (default: the one tab on an allowed site)"},
			&urfave.BoolFlag{Name: "submit", Usage: "submit the form, as a fill without --only does"},
			&urfave.BoolFlag{Name: "no-submit", Usage: "fill without submitting"},
			&urfave.BoolFlag{Name: "yes", Usage: "with new-passkey, replace the account's passkey without asking"},
		),
		Action: func(ctx context.Context, cmd *urfave.Command) error {
			return runFill(ctx, cmd, deps, out)
		},
	}
}

// fillOptions reads the arguments of fill. No error quotes a positional
// argument or a field name, either of which may be a secret typed by mistake.
func fillOptions(cmd *urfave.Command) (fill.Options, error) {
	var opts fill.Options
	switch args := cmd.Args(); {
	case args.Len() > 1:
		return opts, &usageError{msg: "fill takes at most one <name> argument; name fields with --only"}
	case args.Len() == 1 && args.First() == "":
		return opts, &usageError{msg: "<name> is empty"}
	default:
		opts.Alias = args.First()
	}
	var err error
	if opts.Only, err = fill.ParseOnly(cmd.StringSlice("only")); err != nil {
		return opts, &usageError{msg: "--only: " + err.Error()}
	}
	newPasskey := slices.Contains(opts.Only, fill.FieldNewPasskey)
	signsIn := slices.Contains(opts.Only, vault.FieldPasskey)
	switch {
	case cmd.IsSet("yes") && !newPasskey:
		return opts, &usageError{msg: "--yes goes with --only new-passkey"}
	case (newPasskey || signsIn) && (cmd.IsSet("submit") || cmd.IsSet("no-submit")):
		return opts, &usageError{msg: "a passkey has no form to submit; drop --submit and --no-submit"}
	case cmd.IsSet("submit") && cmd.IsSet("no-submit"):
		return opts, &usageError{msg: "give --submit or --no-submit, not both"}
	case cmd.IsSet("submit"):
		submit := cmd.Bool("submit")
		opts.Submit = &submit
	case cmd.IsSet("no-submit"):
		submit := !cmd.Bool("no-submit")
		opts.Submit = &submit
	}
	if opts.TargetID = cmd.String("target"); opts.TargetID == "" && cmd.IsSet("target") {
		return opts, &usageError{msg: "--target is empty"}
	}
	return opts, nil
}

func runFill(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	opts, err := fillOptions(cmd)
	if err != nil {
		return err
	}
	binding, err := resolveBinding(ctx, cmd)
	if err != nil {
		return err
	}
	if deps, err = deps.selectStore(ctx, cmd); err != nil {
		return err
	}
	opts.Replace = func(ctx context.Context, account vault.AccountSummary) error {
		return confirmNewPasskey(ctx, cmd, deps.Prompter, account)
	}
	if !cmd.Bool("yes") && (cmd.Bool("json") || !deps.Prompter.Terminal()) {
		opts.CannotReplace = &usageError{msg: "the account has a passkey; replacing it needs --yes without a terminal " +
			"or with --json. The page is still waiting"}
	}
	result, err := recorded{operations{deps, terminalGrant}}.fill(ctx, deps.bound(binding), opts)
	if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return writeJSON(out, result)
	}
	if result.Passkey != nil {
		return writePasskey(out, result)
	}
	submitted := "submitted"
	if !result.Submitted {
		submitted = "not submitted"
	}
	if result.Steps > 1 {
		submitted += fmt.Sprintf(" over %d pages", result.Steps)
	}
	if ending := result.Ending(); ending != "" {
		submitted += "; " + ending
	}
	name, why := accountOf(result)
	on := result.Origin
	if result.Frame != "" {
		on = "a frame of " + result.Frame + " on " + on
	}
	_, err = fmt.Fprintf(out, "Filled %s of %s on %s (target %s), %s%s\n",
		strings.Join(result.Filled, ", "), name, on, result.Target, submitted, why)
	return err
}

// accountOf names the account of result, and says why where it is left out.
func accountOf(result fill.Result) (name, why string) {
	if result.AliasWithheld != "" {
		return "an account", "; its name is left out: " + result.AliasWithheld
	}
	return fmt.Sprintf("account %q", result.Alias), ""
}

// confirmNewPasskey asks before the account's passkey is replaced.
func confirmNewPasskey(ctx context.Context, cmd *urfave.Command, prompter Prompter, account vault.AccountSummary) error {
	if cmd.Bool("yes") {
		return nil
	}
	defer prompter.Close()
	yes, err := askYesNo(ctx, prompter, fmt.Sprintf("Replace the passkey of account %q for %s? [y/N] ",
		account.Alias, account.Passkey.RPID))
	if err != nil {
		return err
	}
	if !yes {
		return fill.ErrNotReplaced
	}
	// The terminal is restored before anything is written to it.
	return prompter.Close()
}

func writePasskey(out io.Writer, result fill.Result) error {
	k := result.Passkey
	if k.Status == fill.PasskeyWaiting {
		_, err := fmt.Fprintf(out, "Waiting for %s (target %s) to ask for a passkey; nothing was filled. "+
			"Press the site's button, then run the same command again\n", result.Origin, result.Target)
		return err
	}
	verb := "Added a passkey to"
	switch k.Status {
	case fill.PasskeyReplaced:
		verb = "Replaced the passkey of"
	case fill.PasskeySigned:
		verb = "Signed the passkey request of the page with"
	}
	kind := ""
	if *k.Classical {
		kind = " (classical, breakable by a large quantum computer)"
	}
	name, why := accountOf(result)
	_, err := fmt.Fprintf(out, "%s %s for %s on %s (target %s), with %s%s%s\n",
		verb, name, k.RPID, result.Origin, result.Target, k.Algorithm, kind, why)
	return err
}

// bound opens the browser the command line names.
func (d Dependencies) bound(binding Binding) func(context.Context) (Browser, error) {
	return func(ctx context.Context) (Browser, error) { return d.OpenBrowser(ctx, binding) }
}

// OpenBrowser connects to the bound browser, as acred does.
func OpenBrowser(ctx context.Context, binding Binding) (Browser, error) {
	dialCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	var browser Browser
	var err error
	if binding.Extension != "" {
		browser, err = opened(extension.Dial(dialCtx, binding.Extension))
	} else {
		browser, err = opened(binding.Connect(dialCtx))
	}
	if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		message := fmt.Sprintf("%s did not answer within %s", binding, connectTimeout)
		if binding.Extension != "" {
			return nil, extension.Unavailable(binding.Extension, err, message)
		}
		return nil, binding.Unavailable(err, "%s", message)
	}
	return browser, err
}

// opened returns no Browser rather than a nil client in one.
func opened[C Browser](client C, err error) (Browser, error) {
	if err != nil {
		return nil, err
	}
	return client, nil
}
