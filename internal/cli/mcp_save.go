package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/vault"
)

// savePolicy is what the server's arguments let save_account do. Without an
// origin pattern there is no save_account tool.
type savePolicy struct {
	origins   []origin.Pattern
	aliases   []string // path.Match globs; empty allows any alias
	overwrite bool     // may replace accounts that were not saved over MCP
}

func savePolicyFlags() []urfave.Flag {
	return []urfave.Flag{
		&urfave.StringSliceFlag{Name: "allow-save", Usage: `add the save_account tool, for accounts whose every origin matches a pattern (repeatable; "*" matches all)`},
		&urfave.StringSliceFlag{Name: "allow-save-alias", Usage: "let save_account use only aliases that match a glob (repeatable)"},
		&urfave.BoolFlag{Name: "allow-overwrite", Usage: "let save_account replace accounts added at the terminal"},
	}
}

func parseSavePolicy(cmd *urfave.Command) (savePolicy, error) {
	p := savePolicy{aliases: cmd.StringSlice("allow-save-alias"), overwrite: cmd.Bool("allow-overwrite")}
	for _, raw := range cmd.StringSlice("allow-save") {
		// The parse error quotes its input, which may carry a password.
		if strings.Contains(raw, "@") {
			return savePolicy{}, &usageError{msg: "--allow-save: an origin has no user info"}
		}
		pattern, err := origin.ParseSavePattern(raw)
		if err != nil {
			return savePolicy{}, &usageError{msg: "--allow-save: " + err.Error()}
		}
		p.origins = append(p.origins, pattern)
	}
	for _, glob := range p.aliases {
		if _, err := path.Match(glob, ""); err != nil || glob == "" {
			return savePolicy{}, &usageError{msg: fmt.Sprintf("--allow-save-alias: invalid glob %q", glob)}
		}
	}
	return p, nil
}

type saveInput struct {
	Alias     string   `json:"alias" jsonschema:"account alias"`
	Origins   []string `json:"origins" jsonschema:"origins the account may be filled on, such as http://localhost:3000"`
	AllowHTTP bool     `json:"allow_http,omitempty" jsonschema:"permit an http origin that is not loopback"`
	Username  string   `json:"username,omitempty"`
	Password  string   `json:"password,omitempty"`
	TOTP      string   `json:"totp,omitempty" jsonschema:"otpauth:// URI or base32 secret"`
}

// addSaveTool registers save_account. Its arguments hold secrets and the SDK's
// schema errors quote the values they reject, so it is a raw handler that
// validates for itself and never reports a value it rejected there.
func addSaveTool(server *mcp.Server, deps Dependencies, policy savePolicy) {
	input, err := jsonschema.For[saveInput](nil)
	if err != nil {
		panic(err) // saveInput is fixed at build time
	}
	origins := input.Properties["origins"]
	origins.Type, origins.Types, origins.MinItems = "array", nil, jsonschema.Ptr(1)
	resolved, err := input.Resolve(nil)
	if err != nil {
		panic(err)
	}
	output, err := jsonschema.For[accountView](nil)
	if err != nil {
		panic(err)
	}

	server.AddTool(&mcp.Tool{
		Name: "save_account",
		Description: "Create or replace a whole saved account, for credentials you already hold. " +
			"It needs at least one of username, password, and totp. " +
			"The server's policy limits which origins and aliases may be saved.",
		InputSchema:  input,
		OutputSchema: output,
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var view accountView
		in, err := decodeSaveInput(resolved, req.Params.Arguments)
		if err == nil {
			view, err = saveAccount(ctx, deps, policy, in)
		}
		res := &mcp.CallToolResult{}
		if err != nil {
			res.SetError(err)
			return res, nil
		}
		data, err := json.Marshal(view)
		if err != nil {
			return nil, fmt.Errorf("encode account: %w", err)
		}
		res.Content = []mcp.Content{&mcp.TextContent{Text: string(data)}}
		res.StructuredContent = json.RawMessage(data)
		return res, nil
	})
}

// decodeSaveInput checks the arguments against the tool's schema. Its error
// never holds any part of them.
func decodeSaveInput(schema *jsonschema.Resolved, args json.RawMessage) (saveInput, error) {
	var in saveInput
	var value map[string]any
	if json.Unmarshal(args, &value) != nil || schema.Validate(value) != nil || json.Unmarshal(args, &in) != nil {
		return saveInput{}, &usageError{msg: "invalid arguments: save_account takes alias, origins (at least one), " +
			"and optionally allow_http, username, password, and totp, each of the type in its schema"}
	}
	return in, nil
}

// saveAccount writes the account if the policy allows all of it. No error holds
// the username, password, or seed; a refusal names the alias or origin refused.
func saveAccount(ctx context.Context, deps Dependencies, policy savePolicy, in saveInput) (accountView, error) {
	var none accountView
	if vault.ValidateNewAlias(in.Alias) != nil {
		return none, &usageError{msg: `alias must not be empty, ".", or "..", or hold whitespace, control or format characters, or path separators`}
	}
	if len(policy.aliases) > 0 && !slices.ContainsFunc(policy.aliases, func(glob string) bool {
		ok, _ := path.Match(glob, in.Alias) // the syntax was checked at startup
		return ok
	}) {
		return none, notPermitted("the alias matches no --allow-save-alias glob", map[string]any{"alias": in.Alias, "allow_save_alias": policy.aliases})
	}

	rules, bad, err := parseAccountOrigins(in.Origins, in.AllowHTTP)
	if err != nil {
		return none, &usageError{msg: fmt.Sprintf("origins[%d] is not an account origin: want scheme://host[:port] "+
			"with no path, query, or user info; http on a host that is not loopback needs allow_http", bad)}
	}
	if err := validateNewOrigins(rules); err != nil {
		return none, err
	}
	for i, rule := range rules {
		if !slices.ContainsFunc(policy.origins, func(p origin.Pattern) bool { return p.MatchesRule(rule) }) {
			allowed := make([]string, len(policy.origins))
			for j, p := range policy.origins {
				allowed[j] = p.String()
			}
			return none, notPermitted(fmt.Sprintf("origins[%d] matches no --allow-save pattern", i),
				map[string]any{"origin": rule.String(), "allow_save": allowed})
		}
	}

	account := vault.Account{
		Alias: in.Alias, Origins: in.Origins, Username: in.Username, Password: in.Password,
		CreatedVia: vault.CreatedViaMCP,
	}
	if account.TOTP, err = parseSeed(in.TOTP); err != nil {
		return none, err
	}
	var mayReplace func(vault.AccountSummary) error
	if !policy.overwrite {
		mayReplace = func(old vault.AccountSummary) error {
			if old.CreatedVia == vault.CreatedViaMCP {
				return nil
			}
			return notPermitted("the account was added at the terminal; replacing it needs --allow-overwrite",
				map[string]any{"alias": old.Alias, "created_via": old.CreatedVia})
		}
	}
	accounts, err := deps.accounts()
	if err != nil {
		return none, err
	}
	saved, err := accounts.SaveIf(ctx, account, in.AllowHTTP, mayReplace)
	if err != nil {
		return none, err
	}
	return viewOf(saved), nil
}

func notPermitted(message string, details map[string]any) error {
	return &acrederr.Error{Code: acrederr.NotPermitted, Message: message, Details: details}
}
