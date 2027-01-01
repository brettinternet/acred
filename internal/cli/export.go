package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/backup"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/importer"
	"github.com/brettinternet/acred/internal/vault"
)

func exportCommand(deps Dependencies, out io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:      "export",
		Usage:     "Write every account to a file that another password manager imports",
		ArgsUsage: "<file>",
		Description: `This is for leaving acred. The file is the JSON of a Bitwarden export, NOT
ENCRYPTED: anyone who can read it has every password and TOTP secret in it.
For a copy to keep, use acred backup, which is encrypted and loses nothing.

Run it in a terminal. It warns and asks, then takes what showing a password
takes, tui.reveal: confirm, the default, asks with Touch ID or your login
password, and refuses over SSH and wherever acred cannot ask; allow does not
ask; deny refuses. A file that exists is not replaced.

It lists what the file does not hold, such as passkeys, values that commands
print, and sites that are patterns. No command runs. A site is written to be
filled by Bitwarden on its own scheme, host, and port alone; another manager
may fill wider than acred does, KeePassXC on subdomains and other ports.

   acred export accounts.json`,
		Flags: []urfave.Flag{storeFlag()},
		Action: func(ctx context.Context, cmd *urfave.Command) error {
			return exportAccounts(ctx, cmd, deps, out)
		},
	}
}

// noExport is put before the refusal of an export.
const noExport = "no file was written"

// errNoAccounts is that of an export with nothing to do.
var errNoAccounts = errors.New("there are no accounts; add one with acred account add")

func exportAccounts(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) (err error) {
	if cmd.Args().Len() != 1 || cmd.Args().First() == "" {
		return &usageError{msg: "expected exactly one <file> argument"}
	}
	if cmd.Bool("json") {
		return &usageError{msg: "export does not take --json"}
	}
	if !deps.atTerminal(out) {
		return &usageError{msg: "export needs a terminal, and stdin or stdout is not one"}
	}
	path := cmd.Args().First()
	if path == "-" {
		return &usageError{msg: "export writes a file, and does not print one; name a file"}
	}
	reveal, err := revealSetting(ctx, cmd)
	if err != nil {
		return err
	}
	if deps, err = deps.selectStore(ctx, cmd); err != nil {
		return err
	}
	if err := backup.CanWrite(path); err != nil {
		return err
	}
	// One entry for the export, unless nothing happened: the person declined, or
	// there was nothing to write.
	ops := operations{deps, terminalGrant}
	written, idle := 0, false
	defer func() {
		if !idle {
			ops.recordBulk(ctx, "export", written, err)
		}
	}()
	defer deps.Prompter.Close()
	deps.Prompter.Say("The file is not encrypted: anyone who can read it has every password and TOTP secret in it.")
	yes, err := askYesNo(ctx, deps.Prompter, "Write it? [y/N] ")
	if err != nil {
		return err
	}
	// The dialog and the output need the terminal restored.
	if err := deps.Prompter.Close(); err != nil {
		return fmt.Errorf("restore terminal: %w", err)
	}
	if !yes {
		idle = true
		return errors.New(noExport)
	}
	granted := terminalGrant
	granted.secrets, granted.secretsSetting = reveal, revealKey
	granted.approve = func(ctx context.Context, change confirm.Change) error {
		err := deps.ask(ctx, change, confirmTimeout)
		idle = errors.Is(err, errDeclined)
		return err
	}
	ops.grant = granted
	approved, err := ops.approveExport(ctx)
	if err != nil {
		idle = idle || errors.Is(err, errNoAccounts)
		return vault.Explain(noExport, err)
	}
	entries, left, err := ops.exportEntries(ctx, approved)
	if err != nil {
		return vault.Explain(noExport, err)
	}
	// Printed before the file is made, so that a failure to print leaves none.
	var list strings.Builder
	list.WriteString("Left out of the file:\n")
	left.print(&list)
	list.WriteString("  of every account: the setting for agents\n" +
		"  of every site: how far it fills; Bitwarden keeps it to its own host, and\n" +
		"  KeePassXC also fills on subdomains and other ports\n")
	if _, err := io.WriteString(out, list.String()); err != nil {
		return err
	}
	if len(entries) == 0 {
		idle = true
		return errors.New("no account has anything that the file holds; " + noExport)
	}
	data, err := importer.Bitwarden(entries)
	if err != nil {
		return vault.Explain(noExport, err)
	}
	// A signal that came since the approval.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := backup.Write(path, data, backup.TempExport); err != nil {
		return err
	}
	written = len(entries)
	_, err = fmt.Fprintf(out, "Exported %s to %s\nDelete it once it is imported. For a copy to keep, use acred backup.\n",
		accountCount(len(entries)), shown(path))
	return err
}

// approveExport has the person approve an export of every account, as tui.reveal
// says, and returns the names of the accounts that were approved. It reads no
// secret.
func (o operations) approveExport(ctx context.Context) ([]string, error) {
	if !o.grant.export {
		return nil, refuse("export")
	}
	if err := o.withheld(); err != nil {
		return nil, err
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return nil, err
	}
	names, err := accounts.Names(ctx)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, errNoAccounts
	}
	if o.grant.secrets == revealConfirm {
		if err := o.askToReveal(ctx, confirm.Change{Operation: confirm.Export, Accounts: len(names)}); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// exportEntries is what the file holds of the accounts, which must be the
// approved ones, and what it does not. No command runs.
func (o operations) exportEntries(ctx context.Context, approved []string) ([]importer.Entry, omissions, error) {
	var left omissions
	if !o.grant.export {
		return nil, left, refuse("export")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return nil, left, err
	}
	items, err := accounts.Export(ctx, o.deps.reach, nil)
	if err != nil {
		return nil, left, err
	}
	if !slices.EqualFunc(items, approved, func(i vault.Item, name string) bool { return i.Alias == name }) {
		return nil, left, notPermitted("the accounts changed after the export was approved; run it again", nil)
	}
	var entries []importer.Entry
	for _, item := range items {
		account, err := item.Account()
		if err != nil {
			return nil, left, vault.OfAccount(item.Alias, err)
		}
		entry := exportEntry(account, func(thing string) { left.add(thing, account.Alias) })
		if entry.Username == "" && entry.Password == "" && entry.TOTP == "" &&
			len(entry.Fields) == 0 && len(entry.Hidden) == 0 {
			left.add("the whole account, which has nothing that the file holds", account.Alias)
			continue
		}
		entries = append(entries, entry)
	}
	return entries, left, nil
}

// exportEntry is what the file holds of an account. leave is told of the rest,
// apart from what no account has in the file.
func exportEntry(a vault.Account, leave func(thing string)) importer.Entry {
	entry := importer.Entry{
		Name: a.Alias, Username: a.Username, Password: a.Password,
		Fields: a.Values, Hidden: a.SecretValues,
	}
	if a.TOTP != nil {
		entry.TOTP = a.TOTP.Text(a.Alias)
	}
	for _, f := range []struct{ name, command string }{
		{"username", a.UsernameCommand}, {"password", a.PasswordCommand}, {"TOTP code", a.TOTPCommand},
	} {
		if f.command != "" {
			leave("the " + f.name + ", which a command prints")
		}
	}
	for _, token := range tokenNames(a) {
		leave(fmt.Sprintf("the token %q, which its commands get", token))
	}
	if a.Passkey != nil {
		leave("a passkey")
	}
	for _, site := range a.Origins {
		// No way that Bitwarden matches stops where acred's patterns do.
		if strings.Contains(site, "*") {
			leave("the site " + site + ", a pattern")
			continue
		}
		entry.Sites = append(entry.Sites, site)
		switch a.Match[site] {
		case vault.MatchHost:
			leave("the choice of host for the site " + site)
		case vault.MatchWebsiteAgents:
			leave("the choice of website-agents for the site " + site)
		}
	}
	if vault.OnSites(entry.Sites, a.Page) {
		entry.Opens = a.Page
	}
	return entry
}
