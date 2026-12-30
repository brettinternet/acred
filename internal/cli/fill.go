package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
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
	// OpenBrowser connects to the browser of userDataDir; empty means the default profile.
	OpenBrowser func(ctx context.Context, userDataDir string) (Browser, error)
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
			Flags: []urfave.Flag{
				&urfave.StringFlag{Name: "target", Usage: "page or tab target ID (default: the one tab on an allowed origin)"},
				&urfave.BoolFlag{Name: "no-submit", Usage: "fill without submitting; the values stay in the page"},
				userDataDirFlag(),
			},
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

func userDataDirFlag() urfave.Flag {
	return &urfave.StringFlag{
		Name:        "user-data-dir",
		Usage:       "profile directory of the browser to fill",
		DefaultText: cdp.DefaultProfileDir,
		Sources:     urfave.EnvVars("ACRED_USER_DATA_DIR"),
	}
}

func runFill(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer, run fillFunc) error {
	alias, err := aliasArg(cmd)
	if err != nil {
		return err
	}
	result, err := fillAccount(ctx, deps, cmd.String("user-data-dir"), alias, fill.Options{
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
func fillAccount(ctx context.Context, deps Dependencies, userDataDir, alias string, opts fill.Options, run fillFunc) (fill.Result, error) {
	accounts, err := deps.accounts()
	if err != nil {
		return fill.Result{}, err
	}
	browser, err := deps.OpenBrowser(ctx, userDataDir)
	if err != nil {
		return fill.Result{}, err
	}
	defer browser.Close()

	filler := &fill.Filler{Browser: browser, Accounts: accounts, Queue: deps.Queue}
	return run(filler, ctx, alias, opts)
}

// redactCandidates drops the query, fragment, and user info from the candidate
// tabs in details, and titles made from a URL: a form submitted by GET leaves
// the password or code there.
func redactCandidates(details map[string]any) map[string]any {
	pages, ok := details["candidates"].([]fill.Page)
	if !ok {
		return details
	}
	redacted := make([]fill.Page, len(pages))
	for i, p := range pages {
		u, err := url.Parse(p.URL)
		switch {
		case err != nil:
			p.URL, p.Title = "", ""
		case u.RawQuery != "" || u.Fragment != "" || u.User != nil:
			u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment, u.User = "", false, "", "", nil
			p.URL = u.String()
		}
		if err == nil && titledByURL(p.Title, u) {
			p.Title = ""
		}
		redacted[i] = p
	}
	details = maps.Clone(details)
	details["candidates"] = redacted
	return details
}

// titledByURL reports whether title may be the one Chrome makes for a page
// without one: its URL, usually without the scheme and with escapes such as %20
// decoded. It is judged by the title and the host alone, because the title
// outlives history.replaceState taking the query out of the URL.
func titledByURL(title string, u *url.URL) bool {
	trim := func(s string) string { return strings.TrimPrefix(strings.ToLower(s), "www.") }
	title, host := trim(strings.TrimSpace(title)), trim(u.Hostname())
	if strings.Contains(title, "://") {
		return true
	}
	if host == "" {
		return false
	}
	// Chrome shows a punycode host in Unicode, which cannot be compared.
	if strings.Contains(host, "xn--") && strings.ContainsAny(title, "./?#") {
		return true
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	rest, ok := strings.CutPrefix(title, host)
	return ok && (rest == "" || strings.ContainsRune(":/?#", rune(rest[0])))
}

// openBrowser connects to the browser of a profile directory.
func openBrowser(ctx context.Context, userDataDir string) (Browser, error) {
	profile, err := cdp.ResolveProfile(userDataDir)
	if err != nil {
		return nil, err
	}
	dialCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	client, err := cdp.Connect(dialCtx, profile)
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return nil, &acrederr.Error{
				Code:    acrederr.BrowserUnavailable,
				Message: fmt.Sprintf("the browser for profile %s did not answer within %s", profile.Dir, connectTimeout),
				Details: map[string]any{"user_data_dir": profile.Dir},
				Err:     err,
			}
		}
		return nil, err
	}
	return client, nil
}
