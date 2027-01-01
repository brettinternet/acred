package cli

// The terminal UI's adapter over import, backup, and restore. What is compared,
// asked, written, and refused is in import.go and backup.go.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/brettinternet/acred/internal/backup"
	"github.com/brettinternet/acred/internal/importer"
	"github.com/brettinternet/acred/internal/tui"
	"github.com/brettinternet/acred/internal/vault"
)

// expandHome is path with a leading "~" as the home directory, which a shell
// would have done for a command.
func expandHome(path string) (string, error) {
	rest, ok := strings.CutPrefix(path, "~")
	if !ok || rest != "" && !strings.HasPrefix(rest, string(filepath.Separator)) {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return home + rest, nil
}

// OpenFile reads the export of another manager, or a backup. The file says which
// it is. As the commands do, what fails before the choice is recorded here, and
// the rest where the accounts are written; one that is left is not.
func (c tuiClient) OpenFile(ctx context.Context, path string) (tui.File, error) {
	path, err := expandHome(path)
	// Before anything is typed for a write that would fail.
	if err == nil {
		err = c.Writable(ctx)
	}
	var file importer.File
	if err == nil {
		file, err = readImport(ctx, path)
	}
	switch {
	case errors.Is(err, importer.ErrBackup):
		data, err := backup.Read(path)
		if err == nil {
			err = backup.Check(data)
		}
		if err != nil {
			return nil, c.failedBulk(ctx, "restore", err)
		}
		return &tuiBackupFile{client: c, data: data}, nil
	case err != nil:
		return nil, c.failedBulk(ctx, "import", err)
	}
	return &tuiImport{client: c, path: path, file: file}, nil
}

// failedBulk records an operation that wrote no account, and returns err to be
// drawn.
func (c tuiClient) failedBulk(ctx context.Context, operation string, err error) error {
	c.operations().recordBulk(ctx, operation, 0, err)
	return drawable(err)
}

// tuiImport is an export of another manager. It holds the values of the file,
// none of which is among what it returns.
type tuiImport struct {
	client tuiClient
	path   string
	file   importer.File
	plan   importPlan
}

func (f *tuiImport) Backup() bool { return false }

// inTUI words a reason that names a flag of the command.
func inTUI(reason string) string {
	return strings.ReplaceAll(reason, "needs --allow-http", "needs acred import --allow-http")
}

func (f *tuiImport) Entries(ctx context.Context, _ string) (tui.Entries, error) {
	var none tui.Entries
	plan, err := f.client.operations().compareImport(ctx, f.file, importAgents, false)
	if err != nil {
		return none, f.client.failedBulk(ctx, "import", vault.Explain(noImport, err))
	}
	f.plan = plan
	entries := tui.Entries{Agents: importAgents, Entries: make([]tui.Entry, len(plan.rows))}
	for i, row := range plan.rows {
		e := tui.Entry{Name: row.name, Username: row.username, Sites: row.sites, State: tui.StateNew}
		switch {
		case row.skip != "":
			e.State = tui.StateSkipped
			e.Notes = append(e.Notes, "skipped: "+inTUI(row.skip))
		case row.isHere():
			e.State = tui.StateHere
		case row.Here != nil:
			e.State = tui.StateDifferent
			e.Notes = append(e.Notes, "differs: "+differing(row.Differs))
		}
		for _, thing := range row.left {
			e.Notes = append(e.Notes, "left out: "+inTUI(thing))
		}
		entries.Entries[i] = e
	}
	// After the logins, which alone Write takes.
	for _, other := range plan.other {
		entries.Entries = append(entries.Entries, tui.Entry{
			Name: cut(other.Title), State: tui.StateSkipped, Notes: []string{"skipped: " + notLogin(other)},
		})
	}
	entries.LeftOut = plan.columnsNotRead()
	return entries, nil
}

// Write adds and changes the taken logins, new ones first, as the command does.
func (f *tuiImport) Write(ctx context.Context, taken []int, agents string, _ tui.Ask) (string, error) {
	var added, differ []vault.Imported
	declined := 0
	for i, row := range f.plan.rows {
		switch {
		case !row.takeable():
		case !slices.Contains(taken, i):
			declined++
		case row.Here == nil:
			in := row.Imported
			in.Account.Agents = agents
			added = append(added, in)
		default:
			differ = append(differ, row.Imported)
		}
	}
	ops := f.client.operations()
	n, changed, failed := ops.importLogins(ctx, append(added, differ...), false)
	written := n + changed
	// The account that the import stopped at is in use all the same.
	if errors.Is(failed, vault.ErrSaved) {
		written++
	}
	// One entry for the import, unless it was asked for nothing.
	if written > 0 || failed != nil {
		ops.recordBulk(ctx, "import", written, failed)
	}
	here, skipped := f.plan.counts()
	lines := importEnd(n, changed, here, skipped, declined, f.file.OnDisk, f.path)
	end := strings.Join(lines, " · ")
	switch {
	case errors.Is(failed, context.Canceled):
		return "Stopped · " + end, nil
	case failed != nil:
		return "", drawable(followed(importStopped(failed), end))
	}
	// The warning about the file comes first, as a small window cuts the end.
	slices.Reverse(lines)
	return strings.Join(lines, " · "), nil
}

// tuiBackupFile is a backup to restore. It holds the file, and once opened its
// accounts, but never the passphrase.
type tuiBackupFile struct {
	client   tuiClient
	data     []byte
	incoming []vault.Incoming
}

func (f *tuiBackupFile) Backup() bool { return true }

func (f *tuiBackupFile) Entries(ctx context.Context, passphrase string) (tui.Entries, error) {
	var none tui.Entries
	items, err := backup.Open(f.data, passphrase)
	if err != nil {
		if errors.Is(err, backup.ErrOpen) {
			return none, &tui.PassphraseError{Err: f.client.failedBulk(ctx, "restore", err)}
		}
		return none, f.client.failedBulk(ctx, "restore", err)
	}
	incoming, err := f.client.operations().compare(ctx, items)
	if err != nil {
		return none, f.client.failedBulk(ctx, "restore", vault.Explain(noRestore, err))
	}
	f.incoming = incoming
	reach := f.client.deps.reach
	entries := tui.Entries{Entries: make([]tui.Entry, len(incoming))}
	for i, in := range incoming {
		view := viewOf(in.Account)
		e := tui.Entry{Name: in.Account.Alias, Username: view.username, Sites: in.Account.Origins,
			State: tui.StateNew, Commands: in.Commands}
		why := leftOut(in, reach)
		switch {
		case in.Same:
			e.State = tui.StateHere
		case why != "":
			e.State = tui.StateSkipped
			e.Notes = append(e.Notes, "skipped: "+why)
		case in.Here != nil:
			e.State = tui.StateDifferent
		}
		if in.Here != nil && !in.Same {
			e.Notes = append(e.Notes, "differs: "+andList(in.Differs))
		}
		e.Notes = append(e.Notes, incomingNotes(in, reach)...)
		if k := in.LosesPasskey; k != nil {
			e.LosesPasskey = k.RPID
		}
		entries.Entries[i] = e
	}
	return entries, nil
}

// Write restores the taken accounts, new ones first, as the command does, after
// every approval that they take.
func (f *tuiBackupFile) Write(ctx context.Context, taken []int, _ string, ask tui.Ask) (string, error) {
	var added, replaced []vault.Incoming
	for i, in := range f.incoming {
		switch {
		case !restorable(in) || !slices.Contains(taken, i):
		case in.Here == nil:
			added = append(added, in)
		default:
			replaced = append(replaced, in)
		}
	}
	chosen := append(added, replaced...)
	approve := f.client.deps.approveMoreOr(func(ctx context.Context, question string, _ func(string) error) (bool, error) {
		return ask(ctx, question)
	})
	err := approveIncoming(ctx, chosen, approve)
	if ctx.Err() != nil {
		f.client.operations().recordBulk(ctx, "restore", 0, ctx.Err())
		return "Stopped · " + noRestore, nil
	}
	if err != nil {
		return "", f.client.failedBulk(ctx, "restore", vault.Explain(noRestore, err))
	}
	ops := f.client.operations()
	n, err := ops.restore(ctx, chosen, ctx.Done())
	ops.recordRestore(ctx, n, err)
	left := leftOutOf(f.incoming, f.client.deps.reach)
	end := restored(n)
	switch {
	case errors.Is(err, context.Canceled):
		end = "Stopped · " + end
	case err != nil:
		failed := restoreFailed(chosen, n, err)
		if left != "" {
			failed = followed(failed, left)
		}
		return "", drawable(failed)
	}
	if left != "" {
		end += " · " + left
	}
	return end, nil
}

// NewBackup refuses a path that no backup could be written to, and has the
// person approve one, before any passphrase is typed.
func (c tuiClient) NewBackup(ctx context.Context, path string) (tui.Backup, error) {
	path, err := expandHome(path)
	if err == nil {
		err = backup.CanWrite(path)
	}
	if err != nil {
		return nil, drawable(err)
	}
	// Every backup that was asked for is recorded, as the command's is.
	approved, err := c.operations().approveBackup(ctx)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return nil, c.failedBulk(ctx, "backup", vault.Explain(noBackup, err))
	}
	return &tuiBackup{client: c, path: path, approved: approved}, nil
}

type tuiBackup struct {
	client   tuiClient
	path     string
	approved []string
}

// BackupAsks reports that a backup takes the person's approval.
func (c tuiClient) BackupAsks() bool { return c.reveals == revealConfirm }

func (b *tuiBackup) Check(passphrase string) error {
	if !backup.LongEnough(passphrase) {
		return errors.New(shortPassphrase)
	}
	return nil
}

func (b *tuiBackup) NewPassphrase() (string, error) { return backup.NewPassphrase() }

func (b *tuiBackup) Write(ctx context.Context, passphrase string) (string, error) {
	sealed, err := b.client.operations().sealBackup(ctx, b.approved, passphrase)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = backup.Write(b.path, sealed, backup.Temp)
	}
	if err != nil {
		return "", b.client.failedBulk(ctx, "backup", vault.Explain(noBackup, err))
	}
	b.client.operations().recordBulk(ctx, "backup", len(b.approved), nil)
	return backedUp(len(b.approved), b.path), nil
}

// Abandon records a backup that was approved and then left.
func (b *tuiBackup) Abandon() {
	b.client.operations().recordBulk(context.Background(), "backup", 0, context.Canceled)
}
