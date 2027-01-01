package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"text/tabwriter"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/vault"
)

// commandCheck is what one of an account's commands did. It holds nothing the
// command printed.
type commandCheck struct {
	Alias  string `json:"alias"`
	Field  string `json:"field"`
	Status string `json:"status"` // statusOK, or the status of a fill's source_failed
}

// checkAccounts runs the commands of the named account, or of every account, and
// reports for each whether it gave a value. It is for a person at a terminal, and
// is neither an operation of a client nor an MCP tool. No TOTP step is reserved,
// since no code is used.
func checkAccounts(ctx context.Context, cmd *urfave.Command, deps Dependencies, out, errOut io.Writer) error {
	if cmd.Args().Len() > 1 {
		return &usageError{msg: "account check takes at most one <name> argument"}
	}
	deps, err := deps.selectStore(ctx, cmd)
	if err != nil {
		return err
	}
	if !deps.Prompter.Terminal() {
		return &usageError{msg: "account check needs a terminal, and stdin is not one"}
	}
	accounts, err := deps.accounts()
	if err != nil {
		return err
	}
	var summaries []vault.AccountSummary
	var unreadable []vault.Unreadable
	if cmd.Args().Present() {
		summary, err := accounts.Lookup(ctx, cmd.Args().First())
		if acrederr.IsCode(err, acrederr.UnknownAccount) {
			return unknownAlias()
		}
		if err != nil {
			return err
		}
		summaries = []vault.AccountSummary{summary}
	} else {
		listing, err := accounts.List(ctx, "")
		if err != nil {
			return err
		}
		summaries, unreadable = listing.Accounts, listing.Unreadable
	}

	checks, failed := []commandCheck{}, false
	for _, summary := range summaries {
		// The commands are in the secret.
		account, err := accounts.Reveal(ctx, summary)
		if err != nil {
			return vault.OfAccount(summary.Alias, err)
		}
		for _, c := range []struct{ field, command string }{
			{vault.FieldUsername, account.UsernameCommand},
			{vault.FieldPassword, account.PasswordCommand},
			{vault.FieldTOTP, account.TOTPCommand},
		} {
			if c.command == "" {
				continue
			}
			if c.field == vault.FieldTOTP {
				_, err = accounts.RunTOTPCommand(ctx, account, summary.TOTPDigits)
			} else {
				_, err = accounts.RunCommand(ctx, account, c.field)
			}
			status := statusOK
			if err != nil {
				failure, ok := errors.AsType[*acrederr.Error](err)
				if !ok || failure.Code != acrederr.SourceFailed {
					// Such as a token that cannot be read.
					return vault.OfAccount(summary.Alias, err)
				}
				status, failed = fmt.Sprint(failure.Details["status"]), true
			}
			checks = append(checks, commandCheck{account.Alias, c.field, status})
		}
	}

	switch {
	case cmd.Bool("json"):
		err = writeJSON(out, struct {
			Checks     []commandCheck   `json:"checks"`
			Unreadable []unreadableView `json:"unreadable,omitempty"`
		}{checks, unreadableViews(unreadable)})
	case len(checks) == 0 && len(unreadable) > 0:
	case len(checks) == 0:
		_, err = fmt.Fprintln(errOut, "No commands to check.")
	default:
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tFIELD\tSTATUS")
		for _, c := range checks {
			fmt.Fprintf(w, "%s\t%s\t%s\n", shown(c.Alias), c.Field, c.Status)
		}
		err = w.Flush()
	}
	if !cmd.Bool("json") {
		sayUnreadable(errOut, unreadable)
	}
	if err == nil && failed {
		return errReported
	}
	return incomplete(unreadable, err)
}
