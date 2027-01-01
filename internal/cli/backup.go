package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/backup"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/vault"
)

func backupCommand(deps Dependencies, out, errOut io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:      "backup",
		Usage:     "Write every account to one encrypted file",
		ArgsUsage: "<file>",
		Description: `The file holds every account whole: passwords, TOTP secrets, passkeys,
commands, sites, and settings for agents, and no token. It is as safe as its
passphrase.
Run it in a terminal. It asks for a passphrase of at least 12 characters,
typed twice; press Enter to have one of 6 random words made and shown once.
A file that exists is not replaced.

It hands out every secret, so it takes what showing a password takes,
tui.reveal: confirm, the default, asks with Touch ID or your login password,
and refuses over SSH and wherever acred cannot ask; allow does not ask; deny
refuses. Set it with $ACRED_TUI_REVEAL or the configuration file.

Try the file afterwards: acred restore in the same store says every account
is the same, and changes nothing.

   acred backup accounts.acred`,
		Flags: []urfave.Flag{storeFlag()},
		Action: func(ctx context.Context, cmd *urfave.Command) error {
			return backUp(ctx, cmd, deps, out, errOut)
		},
	}
}

func restoreCommand(deps Dependencies, out, errOut io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:      "restore",
		Usage:     "Bring accounts back from a backup",
		ArgsUsage: "<file>",
		Description: `Run it in a terminal. It asks for the passphrase and lists the accounts of
the file, each new, the same, or different here. It asks once before adding
the new ones, and for each different one before replacing it; the default
keeps the one that is here. Accounts that are not in the file are left alone.
A restored account keeps its commands, which then run on this computer, so
each one takes your approval, as account add does, and so does one that lets
agents use a whole website. The list says which of the tokens they name are not
saved here.

   acred restore accounts.acred
   acred restore accounts.acred --store file`,
		Flags: []urfave.Flag{storeFlag()},
		Action: func(ctx context.Context, cmd *urfave.Command) error {
			return restoreBackup(ctx, cmd, deps, out, errOut)
		},
	}
}

// backupFile reads the one argument of backup and restore, and requires the
// terminal that a passphrase and the questions take.
func backupFile(cmd *urfave.Command, deps Dependencies, errOut io.Writer) (string, error) {
	if cmd.Args().Len() != 1 || cmd.Args().First() == "" {
		return "", &usageError{msg: "expected exactly one <file> argument"}
	}
	if cmd.Bool("json") {
		return "", &usageError{msg: cmd.Name + " does not take --json"}
	}
	// A passphrase that acred makes is shown on stderr, and must not go to a file.
	if !deps.Prompter.Terminal() || deps.IsTerminal == nil || !deps.IsTerminal(errOut) {
		return "", &usageError{msg: cmd.Name + " needs a terminal, and stdin or stderr is not one"}
	}
	return cmd.Args().First(), nil
}

// noBackup is put before the refusal of a backup, and noRestore before that of a
// restore.
const (
	noBackup  = "no backup was written"
	noRestore = "nothing was restored"
)

func backUp(ctx context.Context, cmd *urfave.Command, deps Dependencies, out, errOut io.Writer) (err error) {
	path, err := backupFile(cmd, deps, errOut)
	if err != nil {
		return err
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
	granted := terminalGrant
	granted.secrets, granted.secretsSetting = reveal, revealKey
	granted.approve = func(ctx context.Context, change confirm.Change) error {
		return deps.ask(ctx, change, confirmTimeout)
	}
	ops := operations{deps, granted}
	written := 0
	defer func() { ops.recordBulk(ctx, "backup", written, err) }()
	approved, err := ops.approveBackup(ctx)
	if err != nil {
		return vault.Explain(noBackup, err)
	}
	defer deps.Prompter.Close()
	passphrase, err := newPassphrase(ctx, deps.Prompter)
	if err != nil {
		return err
	}
	// Output needs the terminal restored.
	if err := deps.Prompter.Close(); err != nil {
		return fmt.Errorf("restore terminal: %w", err)
	}
	sealed, err := ops.sealBackup(ctx, approved, passphrase)
	if err != nil {
		return vault.Explain(noBackup, err)
	}
	if err := backup.Write(path, sealed, backup.Temp); err != nil {
		return err
	}
	written = len(approved)
	_, err = fmt.Fprintln(out, backedUp(len(approved), path))
	return err
}

// approveBackup has the person approve a backup of every account, as tui.reveal
// says, and returns the names of the accounts that were approved.
func (o operations) approveBackup(ctx context.Context) ([]string, error) {
	if !o.grant.backup {
		return nil, refuse("back up")
	}
	// Before the store is asked anything.
	if err := o.withheld(); err != nil {
		return nil, err
	}
	// Read whole before anything is asked, so that whatever stops a backup does so
	// before an approval or a passphrase.
	items, err := o.exportAccounts(ctx)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("there are no accounts; add one with acred account add")
	}
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.Alias
	}
	if o.grant.secrets == revealConfirm {
		if err := o.askToReveal(ctx, confirm.Change{Operation: confirm.Backup, Accounts: len(names)}); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// sealBackup is the backup of every account, which must be the approved ones.
func (o operations) sealBackup(ctx context.Context, approved []string, passphrase string) ([]byte, error) {
	if !o.grant.backup {
		return nil, refuse("back up")
	}
	items, err := o.exportAccounts(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.EqualFunc(items, approved, func(i vault.Item, name string) bool { return i.Alias == name }) {
		return nil, notPermitted("the accounts changed after the backup was approved; run it again", nil)
	}
	return backup.Seal(items, passphrase)
}

// exportAccounts is every account of the store, none of which a restore would
// leave out.
func (o operations) exportAccounts(ctx context.Context) ([]vault.Item, error) {
	accounts, err := o.deps.accounts()
	if err != nil {
		return nil, err
	}
	reach := o.deps.reach
	return accounts.Export(ctx, reach, func(a vault.Account) error {
		rename := "rename it: " + vault.AccountCommand("acred account edit", a.Alias, " --name <shorter name>"+reach)
		if !websiteAskable(a.Alias, a.Origins, a.Match) {
			return errors.New("agents' use of this account's websites could not be approved at a restore; " +
				rename + ", or set fewer of its sites to website-agents: " +
				vault.AccountCommand("acred account edit", a.Alias, " --site <site> --match website"+reach))
		}
		if !a.HasCommand() || commandAskable(a.Alias, a.Origins, tokenNames(a)) {
			return nil
		}
		remedy := rename
		// Where no name is short enough, it is the rest of the question.
		if !commandAskable("a", a.Origins, tokenNames(a)) {
			remedy = "remove it with " + vault.AccountCommand("acred account rm", a.Alias, reach) +
				" and add it again with fewer sites or tokens"
		}
		return errors.New("this account's command could not be approved at a restore; " + remedy)
	})
}

var shortPassphrase = fmt.Sprintf("a passphrase has at least %d characters", backup.MinPassphrase)

const passphrasesDiffer = "the two passphrases differ"

// backedUp is what a backup says when it is written.
func backedUp(accounts int, path string) string {
	return fmt.Sprintf("Backed up %s to %s", accountCount(accounts), path)
}

// newPassphrase asks for the passphrase of a new backup until it is typed twice,
// or makes one if none is typed.
func newPassphrase(ctx context.Context, prompter Prompter) (string, error) {
	for {
		passphrase, err := prompter.Secret(ctx, "Passphrase (empty to have one made): ")
		if err != nil {
			return "", err
		}
		if passphrase == "" {
			if passphrase, err = backup.NewPassphrase(); err != nil {
				return "", err
			}
			prompter.Say("Write this passphrase down; it is not shown again:\n\n    " + passphrase + "\n")
			return passphrase, nil
		}
		if !backup.LongEnough(passphrase) {
			prompter.Say(shortPassphrase)
			continue
		}
		again, err := prompter.Secret(ctx, "Passphrase again: ")
		if err != nil {
			return "", err
		}
		if again == passphrase {
			return passphrase, nil
		}
		prompter.Say(passphrasesDiffer)
	}
}

func accountCount(n int) string {
	if n == 1 {
		return "1 account"
	}
	return fmt.Sprintf("%d accounts", n)
}

func restoreBackup(ctx context.Context, cmd *urfave.Command, deps Dependencies, out, errOut io.Writer) error {
	path, err := backupFile(cmd, deps, errOut)
	if err != nil {
		return err
	}
	if deps, err = deps.selectStore(ctx, cmd); err != nil {
		return err
	}
	ops := operations{deps, terminalGrant}
	// What ends before the choice is recorded here, and the rest where the
	// accounts are written.
	choosing := false
	defer func() {
		if !choosing && err != nil {
			ops.recordBulk(ctx, "restore", 0, err)
		}
	}()
	accounts, err := deps.accounts()
	if err != nil {
		return err
	}
	// Before anything is typed for a restore that would fail.
	if err := accounts.CheckKey(); err != nil {
		return err
	}
	data, err := backup.Read(path)
	if err != nil {
		return err
	}
	if err := backup.Check(data); err != nil {
		return err
	}
	defer deps.Prompter.Close()
	passphrase, err := deps.Prompter.Secret(ctx, "Passphrase: ")
	if err != nil {
		return err
	}
	if err := deps.Prompter.Close(); err != nil {
		return fmt.Errorf("restore terminal: %w", err)
	}
	items, err := backup.Open(data, passphrase)
	if err != nil {
		return err
	}
	incoming, err := ops.compare(ctx, items)
	if err != nil {
		return vault.Explain(noRestore, err)
	}
	if err := listIncoming(out, incoming, deps.reach); err != nil {
		return err
	}
	left := leftOutOf(incoming, deps.reach)
	choosing = true
	err = writeIncoming(ctx, cmd, deps, ops, out, incoming)
	if left == "" {
		return err
	}
	if err == nil {
		return errors.New(left)
	}
	return followed(err, left)
}

// leftOutOf names each account that a restore of incoming leaves out, and why,
// or is "" if there is none.
func leftOutOf(incoming []vault.Incoming, reach string) string {
	var left []string
	for _, in := range incoming {
		if why := leftOut(in, reach); why != "" {
			left = append(left, fmt.Sprintf("%q, %s", in.Account.Alias, why))
		}
	}
	if len(left) == 0 {
		return ""
	}
	return "left out " + strings.Join(left, "; left out ")
}

// followed is err with message after it, and without the details that a coded
// error prints below, so that message is on the last line.
func followed(err error, message string) error {
	if coded, ok := errors.AsType[*acrederr.Error](err); ok {
		return &acrederr.Error{Code: coded.Code, Message: coded.Error() + "; " + message, Err: err}
	}
	return fmt.Errorf("%w; %s", err, message)
}

// writeIncoming asks which of incoming to write, and writes them.
func writeIncoming(
	ctx context.Context, cmd *urfave.Command, deps Dependencies, ops operations, out io.Writer,
	incoming []vault.Incoming,
) error {
	chosen, err := chooseIncoming(ctx, cmd, deps, incoming)
	if err != nil {
		ops.recordBulk(ctx, "restore", 0, err)
		return err
	}
	if err := deps.Prompter.Close(); err != nil {
		return fmt.Errorf("restore terminal: %w", err)
	}
	if len(chosen) == 0 {
		_, err = fmt.Fprintln(out, "Nothing to restore; no account was changed")
		return err
	}
	n, err := ops.restore(ctx, chosen, nil)
	ops.recordRestore(ctx, n, err)
	if err != nil {
		return restoreFailed(chosen, n, err)
	}
	_, err = fmt.Fprintln(out, restored(n))
	return err
}

// recordRestore records a restore that wrote n accounts before it ended.
func (o operations) recordRestore(ctx context.Context, n int, err error) {
	// The account that the restore stopped at is in use all the same.
	if errors.Is(err, vault.ErrSaved) {
		n++
	}
	o.recordBulk(ctx, "restore", n, err)
}

// restored is what a restore says when n accounts are written.
func restored(n int) string { return "Restored " + accountCount(n) }

// restoreFailed is a failure of a restore of chosen, of which n were written.
func restoreFailed(chosen []vault.Incoming, n int, err error) error {
	done := make([]string, n)
	for i, in := range chosen[:n] {
		done[i] = fmt.Sprintf("%q", in.Account.Alias)
	}
	switch {
	// The account that failed is not among those left as they were.
	case vault.MayBeWritten(err):
		message := "the restore stopped at a failed save; run it again, which lists what is left to restore"
		if n > 0 {
			message = "restored " + strings.Join(done, ", ") + "; " + message
		}
		return vault.Explain(message, err)
	case n == 0:
		return vault.Explain(noRestore, err)
	}
	return vault.Explain("restored only "+strings.Join(done, ", ")+"; run the restore again for the rest", err)
}

// compare is what restoring items would change.
func (o operations) compare(ctx context.Context, items []vault.Item) ([]vault.Incoming, error) {
	if !o.grant.restore {
		return nil, refuse("restore")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return nil, err
	}
	return accounts.Compare(ctx, o.deps.reach, items)
}

// restore writes the chosen accounts, and returns how many it wrote. It stops
// between two of them once stop is closed.
func (o operations) restore(ctx context.Context, chosen []vault.Incoming, stop <-chan struct{}) (int, error) {
	if !o.grant.restore {
		return 0, refuse("restore")
	}
	accounts, err := o.deps.accounts()
	if err != nil {
		return 0, err
	}
	return accounts.Restore(ctx, chosen, stop)
}

// listIncoming prints what a restore would change. It holds no value of an
// account.
func listIncoming(out io.Writer, incoming []vault.Incoming, reach string) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tSITES\tHERE\tNOTES")
	for _, in := range incoming {
		here, sites := "new", listedSites(viewOf(in.Account))
		if in.Here != nil {
			here = "different"
			if in.Same {
				here = "same"
			}
		}
		notes := incomingNotes(in, reach)
		if leftOut(in, "") != "" {
			notes = append(notes, "left out")
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n",
			shown(in.Account.Alias), sites, here, strings.Join(notes, "; "))
	}
	return w.Flush()
}

// incomingNotes are what is said of an account of a backup beside its name and
// sites. None holds a value of it.
func incomingNotes(in vault.Incoming, reach string) []string {
	var notes []string
	if in.Here != nil {
		if was := listedSites(viewOf(*in.Here)); was != listedSites(viewOf(in.Account)) {
			notes = append(notes, "sites here: "+was)
		}
	}
	if in.Commands {
		notes = append(notes, "runs commands on this computer")
	}
	if len(in.Tokens) > 0 {
		notes = append(notes, "tokens: "+shownNames(in.Tokens))
	}
	if len(in.MissingTokens) > 0 {
		how := "acred token add" + reach
		if slices.ContainsFunc(in.MissingTokens, func(name string) bool { return vault.ValidateNewAlias(name) != nil }) {
			// Its account names it, so a token under a new name is not enough.
			how += " takes no such name: save under another, then the account again with --token"
		}
		notes = append(notes, "not saved here: "+shownNames(in.MissingTokens)+" ("+how+")")
	}
	if in.LoosensAgents() {
		notes = append(notes, fmt.Sprintf("lets agents do more: %s, here %s", in.Account.Agents, in.Here.Agents))
	}
	if len(in.Websites) > 0 {
		notes = append(notes, "lets agents do more: anywhere on "+strings.Join(in.Websites, ", "))
	}
	if in.LosesPasskey != nil {
		notes = append(notes, "loses the passkey here")
	}
	return notes
}

// restorable reports whether the person decides if in is written.
func restorable(in vault.Incoming) bool { return !in.Same && leftOut(in, "") == "" }

// shown is a name, or other text of a store or a file, as text prints it: quoted
// if drawn as it is it would not show all of itself.
func shown(text string) string {
	if vault.HidesCharacters(text) {
		return strconv.Quote(text)
	}
	return text
}

func shownNames(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = shown(name)
	}
	return strings.Join(quoted, ", ")
}

// approvals are what writing in takes the person's approval for: letting agents
// do more, and a command, which can hand over whatever it reaches.
func approvals(in vault.Incoming) []confirm.Change {
	var changes []confirm.Change
	if in.LoosensAgents() {
		changes = append(changes, confirm.Change{
			Operation: confirm.SetAgents, Alias: in.Account.Alias,
			Origins: in.Account.AgentSites(), Agents: in.Account.Agents,
		})
	}
	if len(in.Websites) > 0 {
		changes = append(changes, confirm.Change{
			Operation: confirm.SetWebsite, Alias: in.Account.Alias, Origins: in.Websites,
		})
	}
	if in.Commands {
		changes = append(changes, commandSave(in.Account.Alias, in.Account.Origins, in.Tokens, in.Here != nil))
	}
	return changes
}

// leftOut says why a restore does not write in, and what to do about it, or ""
// if it does or need not. A question that cannot be shown whole is never
// answered, so its account does not keep the others from being restored.
func leftOut(in vault.Incoming, reach string) string {
	switch {
	case in.Same:
		return ""
	case in.Commands && !commandAskable(in.Account.Alias, in.Account.Origins, in.Tokens):
		if !commandAskable("a", in.Account.Origins, in.Tokens) {
			return "whose command has too many sites or tokens to ask your approval of; " +
				"add it with acred account add" + reach + " and fewer of them"
		}
		return "whose command is too long to ask your approval of; " +
			"give it a shorter name where it was backed up, and back up again"
	}
	for _, change := range approvals(in) {
		if _, err := change.Text(); err != nil {
			// Once removed here it is new, and has to be asked about as one.
			if !websiteAskable(in.Account.Alias, in.Account.Origins, in.Account.Match) {
				return "which has too long a name, or too many websites for agents, to ask your approval of; " +
					"change that where it was backed up, and back up again"
			}
			return "which is too long to ask whether agents may do more with it; remove it here with " +
				vault.AccountCommand("acred account rm", in.Account.Alias, reach) + ", then restore again"
		}
	}
	return ""
}

// websiteAskable reports whether the question to let agents use a new account
// on every website it is set to, if any, can be shown whole.
func websiteAskable(alias string, origins []string, match map[string]string) bool {
	domains := vault.Account{Origins: origins, Match: match}.NewlyForAgents(nil)
	if len(domains) == 0 {
		return true
	}
	_, err := confirm.Change{Operation: confirm.SetWebsite, Alias: alias, Origins: domains}.Text()
	return err == nil
}

// chooseIncoming asks which accounts to write: one question for the new ones,
// and one for each that differs. Each one chosen that lets agents do more, or
// has a command, takes the approval it would take to save it so. All of it comes
// before anything is written.
func chooseIncoming(
	ctx context.Context, cmd *urfave.Command, deps Dependencies, incoming []vault.Incoming,
) ([]vault.Incoming, error) {
	var added, chosen []vault.Incoming
	// The same ones are not written, so they are not asked about.
	incoming = slices.DeleteFunc(slices.Clone(incoming),
		func(in vault.Incoming) bool { return !restorable(in) })
	for _, in := range incoming {
		if in.Here == nil {
			added = append(added, in)
		}
	}
	if len(added) > 0 {
		yes, err := askYesNo(ctx, deps.Prompter, "Add "+accountCount(len(added))+" marked new? [y/N] ")
		if err != nil {
			return nil, err
		}
		if yes {
			chosen = added
		}
	}
	for _, in := range incoming {
		if in.Here == nil {
			continue
		}
		lost := ""
		if k := in.LosesPasskey; k != nil {
			lost = fmt.Sprintf(" Its passkey for %s here is lost.", shown(k.RPID))
		}
		yes, err := askYesNo(ctx, deps.Prompter,
			fmt.Sprintf("Replace account %q with the one in the backup?%s [y/N] ", in.Account.Alias, lost))
		if err != nil {
			return nil, err
		}
		if !yes {
			continue
		}
		chosen = append(chosen, in)
	}
	if len(chosen) == 0 {
		return nil, nil
	}
	// An approval is asked for with the terminal restored, so that Ctrl-C there
	// withdraws the question.
	if err := deps.Prompter.Close(); err != nil {
		return nil, fmt.Errorf("restore terminal: %w", err)
	}
	if err := approveIncoming(ctx, chosen, deps.approveMore(cmd)); err != nil {
		return nil, err
	}
	return chosen, nil
}

// approveIncoming takes every approval that writing chosen takes.
func approveIncoming(
	ctx context.Context, chosen []vault.Incoming, approve func(context.Context, confirm.Change) error,
) error {
	for _, in := range chosen {
		for _, change := range approvals(in) {
			if err := approve(ctx, change); err != nil {
				return err
			}
		}
	}
	return nil
}
