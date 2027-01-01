package cli

import (
	"context"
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
	origins      []origin.Pattern
	aliases      globs
	overwrite    bool // may replace accounts that were not saved over MCP
	unrestricted bool // any alias, origin, and replacement
}

// globs match the names of accounts, with the syntax of path.Match. None at all
// matches every name.
type globs []string

func (g globs) match(alias string) bool {
	return len(g) == 0 || slices.ContainsFunc(g, func(glob string) bool {
		ok, _ := path.Match(glob, alias) // the syntax was checked at startup
		return ok
	})
}

// parseGlobs reads the globs of a flag.
func parseGlobs(cmd *urfave.Command, flag string) (globs, error) {
	values := cmd.StringSlice(flag)
	for _, glob := range values {
		if _, err := path.Match(glob, ""); err != nil || glob == "" {
			return nil, &usageError{msg: fmt.Sprintf("--%s: invalid glob %q", flag, glob)}
		}
	}
	return values, nil
}

// permitted reports whether the policy lets anything be saved.
func (p savePolicy) permitted() bool { return p.unrestricted || len(p.origins) > 0 }

func (p savePolicy) mayUseAlias(alias string) error {
	if !p.aliases.match(alias) {
		return notPermitted("the alias matches no --allow-save-alias glob", map[string]any{"alias": alias, "allow_save_alias": p.aliases})
	}
	return nil
}

func (p savePolicy) mayUseOrigins(rules []origin.Rule) error {
	if p.unrestricted {
		return nil
	}
	for i, rule := range rules {
		if !slices.ContainsFunc(p.origins, func(pattern origin.Pattern) bool { return pattern.MatchesRule(rule) }) {
			allowed := make([]string, len(p.origins))
			for j, pattern := range p.origins {
				allowed[j] = pattern.String()
			}
			return notPermitted(fmt.Sprintf("origins[%d] matches no --allow-save pattern", i),
				map[string]any{"origin": rule.String(), "allow_save": allowed})
		}
	}
	return nil
}

// mayChange is the check of an account that is changed in part, as by a new
// passkey: what a save of it would have to pass.
func (p savePolicy) mayChange(account vault.AccountSummary) error {
	if err := p.mayUseAlias(account.Alias); err != nil {
		return err
	}
	if !p.unrestricted {
		rules, _, err := parseAccountOrigins(account.Origins, true)
		if err != nil {
			return err
		}
		if err := p.mayUseOrigins(rules); err != nil {
			return err
		}
	}
	if check := p.mayReplace(); check != nil {
		return check(&account)
	}
	return nil
}

// mayReplace is the check of an account a save would replace, or nil if any may
// be replaced.
func (p savePolicy) mayReplace() func(*vault.AccountSummary) error {
	if p.unrestricted || p.overwrite {
		return nil
	}
	return func(old *vault.AccountSummary) error {
		if old == nil || old.CreatedVia == vault.CreatedViaMCP {
			return nil
		}
		return notPermitted("the account was not saved over MCP; replacing it needs --allow-overwrite",
			map[string]any{"alias": old.Alias, "created_via": old.CreatedVia})
	}
}

func savePolicyFlags() []urfave.Flag {
	return []urfave.Flag{
		&urfave.StringSliceFlag{Name: "allow-save", Usage: `add the save_account tool, and let fill add passkeys, for accounts whose every origin matches a pattern (repeatable; "*" matches all)`},
		&urfave.StringSliceFlag{Name: "allow-save-alias", Usage: "let save_account and new-passkey use only aliases that match a glob (repeatable)"},
		&urfave.BoolFlag{Name: "allow-overwrite", Usage: "let save_account and new-passkey change accounts not saved over MCP"},
	}
}

func parseSavePolicy(cmd *urfave.Command) (savePolicy, error) {
	p := savePolicy{overwrite: cmd.Bool("allow-overwrite")}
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
	var err error
	p.aliases, err = parseGlobs(cmd, "allow-save-alias")
	return p, err
}

type saveInput struct {
	Alias     string   `json:"alias" jsonschema:"account name: 1 to 64 ASCII letters, digits, '.', '_', '-', '@', or '+', starting with a letter or digit"`
	Origins   []string `json:"origins" jsonschema:"origins the account may be filled on, such as http://localhost:3000"`
	AllowHTTP bool     `json:"allow_http,omitempty" jsonschema:"permit an http origin that is not loopback"`
	Username  string   `json:"username,omitempty"`
	Password  string   `json:"password,omitempty"`
	Generate  bool     `json:"generate_password,omitempty" jsonschema:"store a random password, never returned, in place of password"`
	TOTP      string   `json:"totp,omitempty" jsonschema:"otpauth:// URI or base32 secret"`

	Fields       map[string]string `json:"fields,omitempty" jsonschema:"further fields that are not secret, by the name the page gives each input"`
	SecretFields map[string]string `json:"secret_fields,omitempty" jsonschema:"further fields that are secret, by name"`
}

// addSaveTool registers save_account.
func addSaveTool(server *mcp.Server, ops recorded) {
	input := schemaFor[saveInput]()
	origins := input.Properties["origins"]
	origins.Type, origins.Types, origins.MinItems = "array", nil, jsonschema.Ptr(1)
	for _, name := range []string{"fields", "secret_fields"} {
		input.Properties[name].Type, input.Properties[name].Types = "object", nil // not null
	}

	addTool(server, &mcp.Tool{
		Name: "save_account",
		Description: "Create or replace a whole saved account, for credentials you already hold. " +
			"It needs at least one of username, password or generate_password, totp, fields, and secret_fields. " +
			"To register a user, save with generate_password, then call fill with new-password in only. " +
			"The server's policy limits which origins and aliases may be saved.",
		InputSchema: input,
	}, "alias, origins (at least one), and optionally allow_http, username, password, generate_password, totp, "+
		"fields, and secret_fields",
		func(ctx context.Context, in saveInput) (accountView, error) {
			watched, seen := ops.watched()
			view, err := saveAccount(ctx, watched, in)
			// Around the whole of it: the policy refuses before the operation.
			ops.recordAccount(ctx, "save", in.Alias, seen, in.Origins, view.Fields, err)
			return view, err
		})
}

// saveAccount writes the account if the policy allows all of it. No error holds
// the username, password, or seed; a refusal names the alias or origin refused.
func saveAccount(ctx context.Context, ops operations, in saveInput) (accountView, error) {
	var none accountView
	policy := ops.grant.save
	if err := checkNewAlias(in.Alias); err != nil {
		return none, err
	}
	// The operation checks the grant again; here a refusal comes before those of
	// what the grant would not let be saved anyway.
	if err := ops.grant.mayName(in.Alias); err != nil {
		return none, err
	}
	if err := policy.mayUseAlias(in.Alias); err != nil {
		return none, err
	}

	rules, err := checkNewOrigins(in.Origins, in.AllowHTTP, "needs allow_http")
	if err != nil {
		return none, err
	}
	if err := policy.mayUseOrigins(rules); err != nil {
		return none, err
	}

	if in.Generate && in.Password != "" {
		return none, &usageError{msg: "give password or generate_password, not both"}
	}
	account := vault.Account{
		Alias: in.Alias, Origins: in.Origins, Username: in.Username, Password: in.Password,
		CreatedVia: vault.CreatedViaMCP,
	}
	if err := addFields(&account, in.Fields, in.SecretFields); err != nil {
		return none, &usageError{msg: "fields and secret_fields: " + err.Error()}
	}
	if account.TOTP, err = parseSeed(in.TOTP); err != nil {
		return none, err
	}
	if in.Generate {
		if account.Password, err = vault.GeneratePassword(vault.GeneratedLength); err != nil {
			return none, err
		}
	}
	view, err := ops.save(ctx, account, in.AllowHTTP)
	return view.forAgent(), err
}

// addFields gives an account that a client sent its further fields, their names
// trimmed as --field's are, so that two that then agree are refused. Its error
// repeats neither names nor values.
func addFields(account *vault.Account, values, secrets map[string]string) error {
	var names []string
	trimmed := func(fields map[string]string) map[string]string {
		out := map[string]string{}
		for name, value := range fields {
			name = strings.TrimSpace(name)
			names = append(names, name)
			out[name] = value
		}
		return out
	}
	account.Values, account.SecretValues = trimmed(values), trimmed(secrets)
	if err := vault.CheckFieldNames(names); err != nil {
		return err
	}
	return vault.CheckFields(account.Values, account.SecretValues)
}

// The refusals of a new account that came from a client, which repeat nothing
// of it.
func checkNewAlias(alias string) error {
	if vault.ValidateNewAlias(alias) != nil {
		return &usageError{msg: "alias: " + vault.NameRule}
	}
	return nil
}

// checkNewOrigins parses them. insecure ends the refusal with what an http
// origin on a host that is not loopback takes.
func checkNewOrigins(origins []string, allowHTTP bool, insecure string) ([]origin.Rule, error) {
	rules, bad, err := parseAccountOrigins(origins, allowHTTP)
	if err != nil {
		return nil, &usageError{msg: fmt.Sprintf("origins[%d] is not an account origin: want scheme://host[:port] "+
			"with no path, query, or user info; http on a host that is not loopback %s", bad, insecure)}
	}
	return rules, validateNewOrigins(rules)
}

func notPermitted(message string, details map[string]any) error {
	return &acrederr.Error{Code: acrederr.NotPermitted, Message: message, Details: details}
}
