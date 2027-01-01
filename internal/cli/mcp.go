package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/vault"
)

func mcpCommand(build BuildInfo, deps Dependencies, errOut io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:  "mcp",
		Usage: "Let an agent list accounts and sign in (an MCP server on stdio)",
		Description: `An agent's tool starts this command; you do not run it by hand. Add it to the
tool's MCP configuration (its browser and store can also be set in
~/.config/acred/config.yaml):

   {"mcpServers": {"acred": {"command": "acred", "args": ["mcp"]}}}

The agent can list accounts and fill them, and acred returns no password to it.
acred account edit --agents limits which accounts any agent may use, and
--account those of this server:

   acred mcp --account 'dev-*'

It cannot save accounts unless --allow-save names the sites it may save. For
example, to allow only apps on this machine:

   acred mcp --allow-save 'http://localhost:*'`,
		Flags: append(append(append([]urfave.Flag{
			&urfave.StringSliceFlag{Name: "account", Usage: "list, fill, and save only accounts whose name matches a glob (repeatable)"},
		}, savePolicyFlags()...), bindingFlags()...), storeFlag()),
		// Each --account, --allow-save, and --allow-save-alias is one value: splitting
		// 'dev-*,*' on the comma would allow every alias.
		DisableSliceFlagSeparator: true,
		Action: func(ctx context.Context, cmd *urfave.Command) error {
			if cmd.Args().Present() {
				return &usageError{msg: "mcp takes no arguments"}
			}
			accounts, err := parseGlobs(cmd, "account")
			if err != nil {
				return err
			}
			policy, err := parseSavePolicy(cmd)
			if err != nil {
				return err
			}
			binding, err := resolveBinding(ctx, cmd)
			if err != nil {
				return err
			}
			deps, err := deps.selectStore(ctx, cmd)
			if err != nil {
				return err
			}
			// Ignore the profile before anything signs in to it. A failure does
			// not stop the server: each connection tries again and refuses.
			if err := binding.Profile.EnsureGitignore(); err != nil {
				fmt.Fprintf(errOut, "acred: %v\n", err)
			}
			granted := mcpGrant(policy)
			granted.accounts = accounts
			err = newMCPServer(ctx, build, deps, binding, granted).Run(ctx, deps.MCPTransport)
			if ctx.Err() != nil {
				return nil // a signal is how the server is stopped
			}
			if err != nil {
				// Not err, which can quote what was read.
				return errors.New("the MCP connection failed: a message could not be read or written")
			}
			return nil
		},
	}
}

type listAccountsInput struct {
	URL string `json:"url,omitempty" jsonschema:"page URL; return only the accounts that may be filled on it"`
}

type listAccountsResult struct {
	Accounts []accountView `json:"accounts"`
	// Unreadable is there if the list leaves out what cannot be read.
	Unreadable *errorPayload `json:"unreadable,omitempty"`
}

type fillInput struct {
	Alias  string   `json:"alias,omitempty" jsonschema:"account alias, from list_accounts"`
	Only   []string `json:"only,omitempty" jsonschema:"fill exactly these fields: username, password, new-password, totp, passkey (alone), new-passkey (alone), or named fields of the account"`
	Target string   `json:"target,omitempty" jsonschema:"page or tab target ID; needed only when more than one tab could be filled"`
	Submit *bool    `json:"submit,omitempty" jsonschema:"submit the form; defaults to true without only and false with it"`
}

// newMCPServer builds the server. Its tool calls are cancelled with ctx, so a
// fill that is waiting when the server is stopped cleans up and returns.
func newMCPServer(ctx context.Context, build BuildInfo, deps Dependencies, binding Binding, granted grant) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "acred", Version: build.Version}, nil)
	server.AddReceivingMiddleware(cancelWith(ctx), structuredToolErrors, named)

	ops := recorded{operations{deps, granted}}
	addTool(server, &mcp.Tool{
		Name: "list_accounts",
		Description: "List saved accounts, the origins each may be filled on, and the fields each can fill; " +
			"passkey says it holds one, which fill signs in with; " +
			"agents confirm says that each fill of it waits for the person to approve. " +
			"An https origin with a *. label covers every host under it. " +
			"unreadable, if given, says that an account or token cannot be read and is not listed. " +
			"Never returns secrets.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, "optionally url", func(ctx context.Context, in listAccountsInput) (listAccountsResult, error) {
		return mcpListAccounts(ctx, ops.operations, in.URL)
	})

	addTool(server, &mcp.Tool{
		Name: "fill",
		Description: "Fill a saved account into the browser. Without only, sign in: fill the username, password, " +
			"and one-time code fields the page shows, with the account's named fields among them, and submit " +
			"(submit defaults to true). One call goes through every page of the sign-in; ended says why it stopped: " +
			"done (not that the site accepted it: check the page before another try, which could lock the account); asked_again (the site may have refused what asked_for names: look at the page before another try, which could lock the account); other_site; " +
			"unclear (fill the rest with only); no_access (look at the page before another try; have the person allow the site in the extension, " +
			"then call again); not_submitted (a person has to finish the form); out_of_time (call again, but look at the page first once a password or code was filled); " +
			"failed (see refusal). With only, fill " +
			"exactly those fields and do not submit (submit defaults to false). A fill that succeeds without " +
			"submitting leaves its values in the page. " +
			"To register, list new-password, with username if the form asks: it writes the account's password " +
			"into the new password field and its confirmation, which signing in never does. " +
			"Without alias, proceed only if exactly one open tab (or the target) is on an origin of exactly one " +
			"saved account, or of exactly one of the same website. On another host of that website, fill may wait up to " +
			"45 seconds while the person is asked whether agents may use the account there, or be refused. A code fill may wait up to 40 seconds for a code no other sign-in is using. " +
			"To add a passkey that acred keeps, list new-passkey alone, press the site's button for adding one, " +
			"and call again; the first call reports passkey.status waiting. The server must be allowed to save " +
			"the account (--allow-save), and never replaces a passkey. The site is told that a user was present, " +
			"and verified where it requires that, on consent given beforehand. To sign in with an account's " +
			"passkey, list passkey alone, press the site's passkey button, and call again; the first call reports " +
			"passkey.status waiting, and the second signed. The site is told the same of the user. A fill of an account with agents confirm waits up to 45 seconds for the person; say that " +
			"you are waiting, and do not repeat a refused one unasked.",
	}, "optionally alias, only, target, and submit", func(ctx context.Context, in fillInput) (fill.Result, error) {
		only, err := fill.ParseOnly(in.Only)
		if err != nil {
			return fill.Result{}, &usageError{msg: "only: " + err.Error()}
		}
		return ops.fill(ctx, deps.bound(binding),
			fill.Options{Alias: in.Alias, Only: only, TargetID: in.Target, Submit: in.Submit})
	})
	if len(granted.save.origins) > 0 {
		addSaveTool(server, ops)
	}
	return server
}

func mcpListAccounts(ctx context.Context, ops operations, pageURL string) (listAccountsResult, error) {
	var none listAccountsResult
	if pageURL != "" {
		if _, err := origin.Normalize(pageURL); err != nil {
			// Not err, which quotes a URL that may carry a password.
			return none, &usageError{msg: "url must be an http or https URL"}
		}
	}
	views, unreadable, err := ops.list(ctx, pageURL)
	if err != nil {
		return none, ops.unnamed(err)
	}
	for i, v := range views {
		views[i] = v.forAgent()
	}
	// An agent is not told of an account that is turned off for agents.
	result := listAccountsResult{
		Accounts: slices.DeleteFunc(views, func(v accountView) bool { return v.Agents == vault.AgentsDeny }),
	}
	if len(unreadable) > 0 {
		said := payloadOf(ops.unnamed(&vault.UnreadableError{Err: unreadable[0].Err}))
		result.Unreadable = &said
	}
	return result, nil
}

// named puts the name that the client gives itself in the context of its
// requests, for the record of activity.
func named(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if session, ok := req.GetSession().(*mcp.ServerSession); ok {
			if params := session.InitializeParams(); params != nil && params.ClientInfo != nil {
				ctx = context.WithValue(ctx, mcpClientKey{}, params.ClientInfo.Name)
			}
		}
		return next(ctx, method, req)
	}
}

// cancelWith cancels a request when ctx is done. The SDK does not: closing a
// session waits for its requests to finish.
func cancelWith(ctx context.Context) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(reqCtx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			reqCtx, cancel := context.WithCancel(reqCtx)
			defer cancel()
			defer context.AfterFunc(ctx, cancel)()
			return next(reqCtx, method, req)
		}
	}
}

// structuredToolErrors gives every failed tool call, including one refused for
// its arguments, the error document the CLI prints with --json.
func structuredToolErrors(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		if r, ok := res.(*mcp.CallToolResult); ok && r != nil && r.GetError() != nil {
			data, err := json.Marshal(errorEnvelope{Error: payloadOf(r.GetError())})
			if err != nil {
				return nil, fmt.Errorf("encode tool error: %w", err)
			}
			r.Content = []mcp.Content{&mcp.TextContent{Text: string(data)}}
		}
		return res, err
	}
}
