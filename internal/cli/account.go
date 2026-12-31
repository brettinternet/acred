package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/origin"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

// accountView is what the CLI prints about an account.
type accountView struct {
	Alias      string   `json:"alias"`
	Origins    []string `json:"origins"`
	Fields     []string `json:"fields"` // names of the values it has
	CreatedVia string   `json:"created_via"`
}

func viewOf(s vault.AccountSummary) accountView {
	// An account saved by an earlier build names none, and lists as [].
	fields := append([]string{}, s.Fields...)
	return accountView{Alias: s.Alias, Origins: s.Origins, Fields: fields, CreatedVia: s.CreatedVia}
}

func accountCommand(deps Dependencies, out io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:  "account",
		Usage: "Manage saved accounts",
		Commands: []*urfave.Command{
			{
				Name:      "add",
				Usage:     "Add or replace an account at the terminal, which prompts for what no command prints",
				ArgsUsage: "<alias>",
				Description: `An empty answer leaves the value out; an account needs at least one value or
command.

   acred account add github --origin https://github.com
   acred account add stripe --origin https://dashboard.stripe.com \
     --password-command 'bw get password stripe'

For subdomains that cannot be listed ahead of time, start an https host with "*.":

   acred account add staging --origin 'https://*.preview.example.com'

Use the narrowest wildcard that works: any subdomain it covers, including an
abandoned one, can receive the password.`,
				Flags: []urfave.Flag{
					&urfave.StringSliceFlag{Name: "origin", Usage: "origin the account may be filled on (repeatable, at least one)"},
					&urfave.BoolFlag{Name: "allow-http", Usage: "permit an http origin that is not loopback"},
					&urfave.StringFlag{Name: "username-command", Usage: "shell command that prints the username at fill time"},
					&urfave.StringFlag{Name: "password-command", Usage: "shell command that prints the password at fill time"},
					&urfave.StringFlag{Name: "totp-command", Usage: "shell command that prints the current 6-digit TOTP code at fill time"},
				},
				Action: func(ctx context.Context, cmd *urfave.Command) error {
					return addAccount(ctx, cmd, deps, out)
				},
			},
			{
				Name:  "list",
				Usage: "List accounts without their secrets",
				Flags: []urfave.Flag{
					&urfave.StringFlag{Name: "url", Usage: "only accounts that may be filled on this page"},
				},
				Action: func(ctx context.Context, cmd *urfave.Command) error {
					return listAccounts(ctx, cmd, deps, out)
				},
			},
			{
				Name:      "rm",
				Usage:     "Delete an account",
				ArgsUsage: "<alias>",
				Action: func(ctx context.Context, cmd *urfave.Command) error {
					return removeAccount(ctx, cmd, deps, out)
				},
			},
		},
	}
}

// addAccount saves a whole account. Its secrets are only ever read from the
// terminal, never from arguments or the environment; a field may instead name a
// command that prints it. The terminal is required even when nothing is
// prompted for, so commands are registered only there.
func addAccount(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	alias, err := aliasArg(cmd)
	if err != nil {
		return err
	}
	if err := vault.ValidateNewAlias(alias); err != nil {
		return &usageError{msg: err.Error()}
	}
	origins := cmd.StringSlice("origin")
	if len(origins) == 0 {
		return &usageError{msg: "at least one --origin is required"}
	}
	allowHTTP := cmd.Bool("allow-http")
	rules, i, err := parseAccountOrigins(origins, allowHTTP)
	if err != nil {
		// The parse error quotes its input, which may carry a password.
		if strings.Contains(origins[i], "@") {
			return &usageError{msg: "--origin: an origin has no user info"}
		}
		return &usageError{msg: err.Error()}
	}
	if err := validateNewOrigins(rules); err != nil {
		return err
	}
	account := vault.Account{Alias: alias, Origins: origins, CreatedVia: vault.CreatedViaCLI}
	for flag, command := range map[string]*string{
		"username-command": &account.UsernameCommand,
		"password-command": &account.PasswordCommand,
		"totp-command":     &account.TOTPCommand,
	} {
		if !cmd.IsSet(flag) {
			continue
		}
		if *command = cmd.String(flag); strings.TrimSpace(*command) == "" {
			return &usageError{msg: "--" + flag + " is empty"}
		}
	}
	if !deps.Prompter.Terminal() {
		return &usageError{msg: "account add needs a terminal, and stdin is not one"}
	}
	accounts, err := deps.accounts()
	if err != nil {
		return err
	}
	defer deps.Prompter.Close()

	switch _, err := accounts.Lookup(ctx, alias); {
	case err == nil:
		answer, err := deps.Prompter.Line(ctx, fmt.Sprintf("Account %q exists. Replace it? [y/N] ", alias))
		if err != nil {
			return err
		}
		if a := strings.TrimSpace(answer); !strings.EqualFold(a, "y") && !strings.EqualFold(a, "yes") {
			return fmt.Errorf("account %q was not changed", alias)
		}
	case !acrederr.IsCode(err, acrederr.UnknownAccount):
		return err
	}

	if account.UsernameCommand == "" {
		if account.Username, err = deps.Prompter.Line(ctx, "Username (empty to skip): "); err != nil {
			return err
		}
	}
	if account.PasswordCommand == "" {
		if account.Password, err = deps.Prompter.Secret(ctx, "Password (empty to skip): "); err != nil {
			return err
		}
	}
	if account.TOTPCommand == "" {
		seed, err := deps.Prompter.Secret(ctx, "TOTP secret or otpauth URI (empty to skip): ")
		if err != nil {
			return err
		}
		if account.TOTP, err = parseSeed(seed); err != nil {
			return err
		}
	}

	// Output needs the terminal restored.
	if err := deps.Prompter.Close(); err != nil {
		return fmt.Errorf("restore terminal: %w", err)
	}
	if err := accounts.Save(ctx, account, allowHTTP); err != nil {
		return err
	}
	// Read back for the canonical origins.
	saved, err := accounts.Lookup(ctx, alias)
	if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return writeJSON(out, viewOf(saved))
	}
	_, err = fmt.Fprintf(out, "Saved account %q for %s with %s\n",
		alias, strings.Join(saved.Origins, ", "), strings.Join(saved.Fields, ", "))
	return err
}

// parseAccountOrigins parses the origins given for an account. On failure it
// also returns the index of the bad one; the error quotes it.
func parseAccountOrigins(origins []string, allowHTTP bool) ([]origin.Rule, int, error) {
	rules := make([]origin.Rule, len(origins))
	for i, o := range origins {
		var err error
		if rules[i], err = origin.ParseAccountOrigin(o, allowHTTP); err != nil {
			return nil, i, err
		}
	}
	return rules, 0, nil
}

// validateNewOrigins refuses origins that parse but may not be saved.
func validateNewOrigins(rules []origin.Rule) error {
	for _, r := range rules {
		if err := r.ValidateNew(); err != nil {
			return &usageError{msg: err.Error()}
		}
	}
	return nil
}

// parseSeed reads a TOTP seed as entered; a blank one means no TOTP.
func parseSeed(seed string) (*totp.Config, error) {
	if strings.TrimSpace(seed) == "" {
		return nil, nil
	}
	config, err := totp.Parse(seed)
	if err != nil {
		return nil, err
	}
	return &config, nil
}

func listAccounts(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	if cmd.Args().Present() {
		return &usageError{msg: "account list takes no arguments"}
	}
	pageURL := cmd.String("url")
	if cmd.IsSet("url") {
		if _, err := origin.Normalize(pageURL); err != nil {
			// Not err, which quotes a URL that may carry a password.
			return &usageError{msg: "--url must be an http or https URL"}
		}
	}
	accounts, err := deps.accounts()
	if err != nil {
		return err
	}
	views, err := listViews(ctx, accounts, pageURL)
	if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return writeJSON(out, map[string][]accountView{"accounts": views})
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ALIAS\tORIGINS\tFIELDS\tCREATED_VIA")
	for _, v := range views {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", v.Alias, strings.Join(v.Origins, ","), strings.Join(v.Fields, ","), v.CreatedVia)
	}
	return w.Flush()
}

// listViews returns what may be shown of the accounts, filtered by pageURL if set.
func listViews(ctx context.Context, accounts *vault.Service, pageURL string) ([]accountView, error) {
	summaries, err := accounts.List(ctx, pageURL)
	if err != nil {
		return nil, err
	}
	views := make([]accountView, len(summaries))
	for i, s := range summaries {
		views[i] = viewOf(s)
	}
	return views, nil
}

func removeAccount(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	alias, err := aliasArg(cmd)
	if err != nil {
		return err
	}
	accounts, err := deps.accounts()
	if err != nil {
		return err
	}
	if err := accounts.Delete(ctx, alias); err != nil {
		return err
	}
	if cmd.Bool("json") {
		return writeJSON(out, map[string]string{"removed": alias})
	}
	_, err = fmt.Fprintf(out, "Removed account %q\n", alias)
	return err
}

// aliasArg returns the one positional argument. The error never quotes what was
// given, since an extra argument may be a secret typed by mistake.
func aliasArg(cmd *urfave.Command) (string, error) {
	if cmd.Args().Len() != 1 {
		return "", &usageError{msg: "expected exactly one <alias> argument"}
	}
	return cmd.Args().First(), nil
}
