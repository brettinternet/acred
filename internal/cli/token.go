package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/vault"
)

// The token commands are the terminal's alone, so no client's operations have
// them. Nothing here prints a token's value.

func tokenCommand(deps Dependencies, out, errOut io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:  "token",
		Usage: "Keep what opens another credential manager, for account commands",
		Description: `A token is what a command needs to read another credential manager, such as
OP_SERVICE_ACCOUNT_TOKEN or BW_SESSION. Saved here instead of in the
environment, it is given only to the commands of the accounts that name it:

   acred token add op-work
   acred account add github --site github.com \
     --token OP_SERVICE_ACCOUNT_TOKEN=op-work \
     --password-command 'op read op://dev/github/password'

The macOS keychain keeps the stored token from other processes; with the other
stores a process of yours can read it. It does not stop an agent with a shell,
which can read it while a command runs, or run acred with a PATH of its own.`,
		Commands: []*urfave.Command{
			{
				Name:      "add",
				Usage:     "Save a token, or replace one",
				ArgsUsage: "<name>",
				// A name that starts with a hyphen is read as an option. It is not
				// repeated, since it may be the token.
				OnUsageError: func(_ context.Context, _ *urfave.Command, err error, _ bool) error {
					message := err.Error()
					if strings.HasPrefix(message, "flag provided but not defined: ") {
						message = "token add has no such option; if that is the token's name, " + vault.NameRule
					}
					return &usageError{msg: message}
				},
				Description: `It asks for the value without showing it, then takes your approval, or where
acred cannot ask for it, as on Linux and over SSH, your yes at the terminal.

A name is 1 to 64 ASCII letters, digits, ".", "_", "-", "@", or "+", and
starts with a letter or digit.

   acred token add op-work`,
				Flags: []urfave.Flag{storeFlag()},
				Action: func(ctx context.Context, cmd *urfave.Command) error {
					return addToken(ctx, cmd, deps, out)
				},
			},
			{
				Name:    "list",
				Aliases: []string{"ls"},
				Usage:   "Show the names of the saved tokens",
				Flags:   []urfave.Flag{storeFlag()},
				Action: func(ctx context.Context, cmd *urfave.Command) error {
					return listTokens(ctx, cmd, deps, out, errOut)
				},
			},
			{
				Name:      "rm",
				Aliases:   []string{"remove"},
				Usage:     "Remove a token",
				ArgsUsage: "<name>",
				Description: `It asks before removing. In a script, or with --json, pass --yes. The commands
of the accounts that name it fail until it is saved again.

A name that starts with a hyphen goes after "--".

   acred token rm op-work`,
				Flags: []urfave.Flag{
					storeFlag(),
					&urfave.BoolFlag{Name: "yes", Usage: "remove without asking"},
				},
				Action: func(ctx context.Context, cmd *urfave.Command) error {
					return removeToken(ctx, cmd, deps, out)
				},
			},
		},
	}
}

// tokenName is the one argument of add and rm. No error quotes it unless a token
// is saved under it, since the token itself may be typed there by mistake.
func tokenName(cmd *urfave.Command) (string, error) {
	if cmd.Args().Len() != 1 {
		return "", &usageError{msg: "expected exactly one <name> argument"}
	}
	return cmd.Args().First(), nil
}

// refusedTokenName is token add's refusal of name, which says how to remove a
// token that is stored under it.
func refusedTokenName(ctx context.Context, accounts *vault.Service, name string) error {
	message := vault.NameRule
	if saved, err := accounts.TokenVersion(ctx, name); saved != nil || errors.Is(err, vault.ErrDamaged) {
		message += "; remove the token saved under this one with " +
			vault.AccountCommand("acred token rm", name, accounts.Reach)
	}
	return &usageError{msg: message}
}

func tokenStore(ctx context.Context, cmd *urfave.Command, deps Dependencies) (Dependencies, *vault.Service, error) {
	deps, err := deps.selectStore(ctx, cmd)
	if err != nil {
		return deps, nil, err
	}
	accounts, err := deps.accounts()
	return deps, accounts, err
}

func addToken(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	name, err := tokenName(cmd)
	if err != nil {
		return err
	}
	deps, accounts, err := tokenStore(ctx, cmd, deps)
	if err != nil {
		return err
	}
	if vault.ValidateNewAlias(name) != nil {
		return refusedTokenName(ctx, accounts, name)
	}
	if !deps.Prompter.Terminal() {
		return &usageError{msg: "token add needs a terminal, and stdin is not one"}
	}
	// Before anything is typed for a save that would fail.
	if err := accounts.CheckKey(); err != nil {
		return err
	}
	// One that accounts name is a replacement to them, even if it was removed.
	named := accounts.TokenMayBeNamed(ctx, name)
	defer deps.Prompter.Close()
	var value string
	for {
		if value, err = deps.Prompter.Secret(ctx, "Token: "); err != nil {
			return err
		}
		if err = vault.CheckToken(value); err == nil {
			break
		}
		deps.Prompter.Say(err.Error())
	}
	// Output needs the terminal restored.
	if err := deps.Prompter.Close(); err != nil {
		return fmt.Errorf("restore terminal: %w", err)
	}
	asked, err := accounts.TokenVersion(ctx, name)
	if err != nil {
		return err
	}
	change := confirm.Change{Operation: confirm.SaveToken, Alias: name, Replaces: asked != nil || named}
	if err := deps.approveMore(cmd)(ctx, change); err != nil {
		return err
	}
	// What was approved is what is written.
	if err := accounts.PutToken(ctx, name, value, asked); errors.Is(err, vault.ErrTokenChanged) {
		return notPermitted("the token changed while you were asked; nothing was changed, so try again", nil)
	} else if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return writeJSON(out, map[string]string{"token": name})
	}
	_, err = fmt.Fprintf(out, "Saved token %q\n", name)
	return err
}

func listTokens(ctx context.Context, cmd *urfave.Command, deps Dependencies, out, errOut io.Writer) error {
	if cmd.Args().Present() {
		return &usageError{msg: "token list takes no arguments"}
	}
	_, accounts, err := tokenStore(ctx, cmd, deps)
	if err != nil {
		return err
	}
	names, unreadable, err := accounts.Tokens(ctx)
	if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return incomplete(unreadable, writeJSON(out, struct {
			Tokens     []string         `json:"tokens"`
			Unreadable []unreadableView `json:"unreadable,omitempty"`
		}{names, unreadableViews(unreadable)}))
	}
	defer sayUnreadable(errOut, unreadable)
	switch {
	case len(names) == 0 && len(unreadable) > 0:
		return errReported
	case len(names) == 0:
		_, err = fmt.Fprintln(errOut, "No tokens. Add one with: acred token add <name>")
		return err
	}
	for i, name := range names {
		// acred saves no such name, but something else may have.
		names[i] = shown(name)
	}
	_, err = fmt.Fprintln(out, strings.Join(names, "\n"))
	return incomplete(unreadable, err)
}

// errUnknownToken is without the name, as unknownAlias is.
var errUnknownToken = errors.New("no token has that name; see acred token list")

func removeToken(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	name, err := tokenName(cmd)
	if err != nil {
		return err
	}
	deps, accounts, err := tokenStore(ctx, cmd, deps)
	if err != nil {
		return err
	}
	if !vault.ReachableTokenName(name) {
		return errUnknownToken
	}
	// A damaged token may still be removed.
	switch saved, err := accounts.TokenVersion(ctx, name); {
	case errors.Is(err, vault.ErrDamaged):
	case err != nil:
		return err
	case saved == nil:
		return errUnknownToken
	}
	if !cmd.Bool("yes") {
		if cmd.Bool("json") || !deps.Prompter.Terminal() {
			return &usageError{msg: "token rm needs --yes without a terminal or with --json"}
		}
		defer deps.Prompter.Close()
		yes, err := askYesNo(ctx, deps.Prompter,
			fmt.Sprintf("Remove token %q? Commands of accounts that name it then fail. [y/N] ", name))
		if err != nil {
			return err
		}
		if !yes {
			return fmt.Errorf("token %q was not removed", name)
		}
		// Output needs the terminal restored.
		if err := deps.Prompter.Close(); err != nil {
			return fmt.Errorf("restore terminal: %w", err)
		}
	}
	if err := accounts.DeleteToken(ctx, name); errors.Is(err, vault.ErrNotFound) {
		return errUnknownToken
	} else if err != nil {
		return err
	}
	if cmd.Bool("json") {
		return writeJSON(out, map[string]string{"removed": name})
	}
	_, err = fmt.Fprintf(out, "Removed token %q\n", name)
	return err
}

// parseTokens reads --token. No error quotes what was given, which may be the
// token itself.
func parseTokens(cmd *urfave.Command) (map[string]string, error) {
	var tokens map[string]string
	for _, given := range cmd.StringSlice("token") {
		variable, name, ok := strings.Cut(given, "=")
		if _, twice := tokens[variable]; twice || !ok || !vault.ValidVariable(variable) || !vault.ReachableTokenName(name) {
			return nil, &usageError{msg: "--token takes variable=name, each variable once: " +
				"an environment variable and a saved token's name"}
		}
		if tokens == nil {
			tokens = map[string]string{}
		}
		tokens[variable] = name
	}
	return tokens, nil
}

// checkTokens refuses to save an account that names a token that is not saved.
func checkTokens(ctx context.Context, accounts *vault.Service, tokens map[string]string) error {
	for _, name := range tokens {
		switch saved, err := accounts.TokenVersion(ctx, name); {
		case err != nil:
			return err
		case saved == nil:
			return &usageError{msg: "--token names a token that is not saved; " +
				"acred token add saves one and acred token list shows them"}
		}
	}
	return nil
}
