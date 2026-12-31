package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	urfave "github.com/urfave/cli/v3"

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
	// OpenBrowser connects to the bound browser.
	OpenBrowser func(ctx context.Context, binding Binding) (Browser, error)
	// ProbeBrowser connects to the bound browser for doctor, writing nothing.
	ProbeBrowser func(ctx context.Context, binding Binding) (ProbedBrowser, error)
	Queue        *totp.Queue
	Prompter     Prompter
	// MCPTransport carries the mcp command's protocol.
	MCPTransport mcp.Transport
	// Stdin carries the native-host command's protocol.
	Stdin io.Reader
}

func (d Dependencies) accounts() (*vault.Service, error) {
	store, err := d.OpenStore(d.store.Options)
	if err != nil {
		return nil, err
	}
	return &vault.Service{Store: store}, nil
}

func fillCommand(deps Dependencies, out io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:      "fill",
		Usage:     "Fill a saved account into the browser",
		ArgsUsage: "[alias]",
		Description: `Without --only, a fill signs in: it fills the sign-in fields the page shows
(username, password, verification code, and the account's named fields) and
submits. With --only it fills exactly the fields listed and does not submit, so
their values stay in the page. --submit and --no-submit override either default.
Without an alias, exactly one open tab (or the --target one) must be on an
origin of exactly one saved account.

To register, list new-password: it writes the account's password into the new
password field and its confirmation, which signing in never does.

   acred fill                                    any step of a sign-in
   acred fill github                             the same, naming the account
   acred fill github --only password --submit    confirm the password
   acred fill github --only username,password    fill two fields of a larger form
   acred fill aws --only account                 fill a named field
   acred fill dev-user --only username,new-password --submit    register

Defaults for the browser and the secret store can be set in the configuration
file, ~/.config/acred/config.yaml.`,
		Flags: append(append(bindingFlags(), storeFlag()),
			&urfave.StringSliceFlag{Name: "only", Usage: "fill only these fields: " + strings.Join(fill.OnlyNames(), ", ") + ", or named fields (repeatable)"},
			&urfave.StringFlag{Name: "target", Usage: "page or tab target ID (default: the one tab on an allowed origin)"},
			&urfave.BoolFlag{Name: "submit", Usage: "submit the form, as a fill without --only does"},
			&urfave.BoolFlag{Name: "no-submit", Usage: "fill without submitting; the values stay in the page"},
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
		return opts, &usageError{msg: "fill takes at most one <alias> argument; name fields with --only"}
	case args.Len() == 1 && args.First() == "":
		return opts, &usageError{msg: "<alias> is empty"}
	default:
		opts.Alias = args.First()
	}
	var err error
	if opts.Only, err = fill.ParseOnly(cmd.StringSlice("only")); err != nil {
		return opts, &usageError{msg: "--only: " + err.Error()}
	}
	switch {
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
	result, err := fillAccount(ctx, deps, binding, opts)
	if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return writeJSON(out, result)
	}
	submitted := "submitted"
	if !result.Submitted {
		submitted = "not submitted"
	}
	_, err = fmt.Fprintf(out, "Filled %s of account %q on %s (target %s), %s\n",
		strings.Join(result.Filled, ", "), result.Alias, result.Origin, result.Target, submitted)
	return err
}

// fillAccount opens the store and the browser for one fill and closes them after.
func fillAccount(ctx context.Context, deps Dependencies, binding Binding, opts fill.Options) (fill.Result, error) {
	accounts, err := deps.accounts()
	if err != nil {
		return fill.Result{}, err
	}
	// A wrong alias is reported as such with no browser running.
	if opts.Alias != "" {
		if _, err := accounts.Lookup(ctx, opts.Alias); err != nil {
			return fill.Result{}, err
		}
	}
	browser, err := deps.OpenBrowser(ctx, binding)
	if err != nil {
		return fill.Result{}, err
	}
	defer browser.Close()

	filler := &fill.Filler{Browser: browser, Accounts: accounts, Queue: deps.Queue}
	return filler.Fill(ctx, opts)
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
