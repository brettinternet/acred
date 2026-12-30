package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/cdp"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/origin"
)

func mcpCommand(build BuildInfo, deps Dependencies, errOut io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:  "mcp",
		Usage: "Serve the list and fill actions to agents over MCP on stdio",
		Flags: append(savePolicyFlags(), userDataDirFlag()),
		// Each --allow-save and --allow-save-alias is one value: splitting
		// 'dev-*,*' on the comma would allow every alias.
		DisableSliceFlagSeparator: true,
		Action: func(ctx context.Context, cmd *urfave.Command) error {
			if cmd.Args().Present() {
				return &usageError{msg: "mcp takes no arguments"}
			}
			policy, err := parseSavePolicy(cmd)
			if err != nil {
				return err
			}
			userDataDir := cmd.String("user-data-dir")
			profile, err := cdp.ResolveProfile(userDataDir)
			if err != nil {
				return err
			}
			// Ignore the profile before anything signs in to it. A failure does
			// not stop the server: each connection tries again and refuses.
			if err := profile.EnsureGitignore(); err != nil {
				fmt.Fprintf(errOut, "acred: %v\n", err)
			}
			err = newMCPServer(ctx, build, deps, userDataDir, policy).Run(ctx, deps.MCPTransport)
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
}

type fillInput struct {
	Alias  string `json:"alias" jsonschema:"account alias, from list_accounts"`
	Target string `json:"target,omitempty" jsonschema:"page or tab target ID; needed only when not exactly one tab is on an allowed origin"`
	Submit bool   `json:"submit,omitempty" jsonschema:"submit the form; when false the values stay in the page"`
}

// mcpFillResult is fill.Result with the tab named as the input names it.
type mcpFillResult struct {
	Filled    []string `json:"filled"`
	Submitted bool     `json:"submitted"`
	Target    string   `json:"target"`
	Origin    string   `json:"origin"`
}

// newMCPServer builds the server. Its tool calls are cancelled with ctx, so a
// fill that is waiting when the server is stopped cleans up and returns.
func newMCPServer(ctx context.Context, build BuildInfo, deps Dependencies, userDataDir string, policy savePolicy) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "acred", Version: build.Version}, nil)
	server.AddReceivingMiddleware(cancelWith(ctx), structuredToolErrors)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_accounts",
		Description: "List saved accounts and the origins each may be filled on. Never returns secrets.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listAccountsInput) (*mcp.CallToolResult, listAccountsResult, error) {
		views, err := mcpListAccounts(ctx, deps, in.URL)
		return nil, listAccountsResult{Accounts: views}, err
	})

	schema, err := jsonschema.For[fillInput](nil)
	if err != nil {
		panic(err) // fillInput is fixed at build time
	}
	schema.Properties["submit"].Default = json.RawMessage("true")
	addFill := func(name, description string, run fillFunc) {
		mcp.AddTool(server, &mcp.Tool{Name: name, Description: description, InputSchema: schema},
			func(ctx context.Context, _ *mcp.CallToolRequest, in fillInput) (*mcp.CallToolResult, mcpFillResult, error) {
				r, err := fillAccount(ctx, deps, userDataDir, in.Alias, fill.Options{TargetID: in.Target, Submit: in.Submit}, run)
				return nil, mcpFillResult{Filled: r.Filled, Submitted: r.Submitted, Target: r.TargetID, Origin: r.Origin}, err
			})
	}
	addFill("fill_login", "Fill a saved account's username and password into the browser and submit. "+
		"On the first step of a two-step sign-in only the username is filled.", (*fill.Filler).Login)
	addFill("fill_totp", "Fill a saved account's current one-time code into the browser and submit. "+
		"May wait up to 40 seconds for a code no other sign-in is using.", (*fill.Filler).TOTP)
	if len(policy.origins) > 0 {
		addSaveTool(server, deps, policy)
	}
	return server
}

func mcpListAccounts(ctx context.Context, deps Dependencies, pageURL string) ([]accountView, error) {
	if pageURL != "" {
		if _, err := origin.Normalize(pageURL); err != nil {
			// Not err, which quotes a URL that may carry a password.
			return nil, &usageError{msg: "url must be an http or https URL"}
		}
	}
	accounts, err := deps.accounts()
	if err != nil {
		return nil, err
	}
	return listViews(ctx, accounts, pageURL)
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
