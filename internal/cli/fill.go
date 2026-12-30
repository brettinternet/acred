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

	"github.com/brettinternet/acred/internal/cdp"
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
	OpenStore func() (vault.Store, error)
	// OpenBrowser connects to the bound browser.
	OpenBrowser func(ctx context.Context, binding cdp.Binding) (Browser, error)
	Queue       *totp.Queue
	Prompter    Prompter
	// MCPTransport carries the mcp command's protocol.
	MCPTransport mcp.Transport
}

func (d Dependencies) accounts() (*vault.Service, error) {
	store, err := d.OpenStore()
	if err != nil {
		return nil, err
	}
	return &vault.Service{Store: store}, nil
}

type fillFunc func(*fill.Filler, context.Context, string, fill.Options) (fill.Result, error)

func fillCommand(deps Dependencies, out io.Writer) *urfave.Command {
	sub := func(name, usage string, run fillFunc) *urfave.Command {
		return &urfave.Command{
			Name:      name,
			Usage:     usage,
			ArgsUsage: "<alias>",
			Flags: append(bindingFlags(),
				&urfave.StringFlag{Name: "target", Usage: "page or tab target ID (default: the one tab on an allowed origin)"},
				&urfave.BoolFlag{Name: "no-submit", Usage: "fill without submitting; the values stay in the page"},
			),
			Action: func(ctx context.Context, cmd *urfave.Command) error {
				return runFill(ctx, cmd, deps, out, run)
			},
		}
	}
	return &urfave.Command{
		Name:  "fill",
		Usage: "Fill a saved account into the bound browser",
		Commands: []*urfave.Command{
			sub("login", "Fill the username and password, then submit", (*fill.Filler).Login),
			sub("totp", "Fill the current TOTP code, then submit", (*fill.Filler).TOTP),
		},
	}
}

func runFill(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer, run fillFunc) error {
	alias, err := aliasArg(cmd)
	if err != nil {
		return err
	}
	binding, err := resolveBinding(cmd)
	if err != nil {
		return err
	}
	result, err := fillAccount(ctx, deps, binding, alias, fill.Options{
		TargetID: cmd.String("target"),
		Submit:   !cmd.Bool("no-submit"),
	}, run)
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
	_, err = fmt.Fprintf(out, "Filled %s on %s (target %s), %s\n",
		strings.Join(result.Filled, " and "), result.Origin, result.TargetID, submitted)
	return err
}

// fillAccount opens the store and the browser for one fill and closes them after.
func fillAccount(ctx context.Context, deps Dependencies, binding cdp.Binding, alias string, opts fill.Options, run fillFunc) (fill.Result, error) {
	accounts, err := deps.accounts()
	if err != nil {
		return fill.Result{}, err
	}
	browser, err := deps.OpenBrowser(ctx, binding)
	if err != nil {
		return fill.Result{}, err
	}
	defer browser.Close()

	filler := &fill.Filler{Browser: browser, Accounts: accounts, Queue: deps.Queue}
	return run(filler, ctx, alias, opts)
}

// OpenBrowser connects to the bound browser, as acred does.
func OpenBrowser(ctx context.Context, binding cdp.Binding) (Browser, error) {
	dialCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	client, err := binding.Connect(dialCtx)
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return nil, binding.Unavailable(err, "%s did not answer within %s", binding, connectTimeout)
		}
		return nil, err
	}
	return client, nil
}
