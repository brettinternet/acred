---
id: ACRED-78
title: Import, back up, and restore in the terminal UI
status: in-progress
type: feature
priority: low
labels: [cli, security]
parent: ACRED-51
blocked_by: [ACRED-46, ACRED-64, ACRED-76]
files: [internal/tui/, internal/cli/tui.go, docs/]
created: 2026-12-31T18:42:34Z
updated: 2027-01-01T08:53:41Z
---

Do in the terminal UI what `acred import`, `acred backup`, and `acred restore` do, with the accounts of a file in a list to look through before anything is written.

### Intent
An import or a restore is a list of decisions. The commands ask about one account after another, and a person who answers wrong starts again. A list shows all of them, and lets them change their mind before saving.

### Decided
- `i` in the list of accounts reads a file, of another manager or a backup of acred. The file says which it is, so there is one key and one view for both.
- `b` makes a backup.
- **Export stays at the command line.** It is done once, if ever, and a key for it would only be pressed by mistake.
- The operations are those of ACRED-76 and ACRED-64, through the adapter. This item adds views and no rules.

### Requirements
- **Reading a file:** asks for its path, on the computer that acred runs on, which over SSH is not the one the person sits at. A leading `~` works. For a backup, it then asks for the passphrase.
- **The list** has the name, the username, the sites, and one of `new`, `different`, `already here`, or `skipped`, in words and not by color alone. The ones that need a decision come first, then the new ones. The detail lines say which values differ or why it is skipped, and never a value.
- `space` takes an account or leaves it out. New ones start as taken, and different ones as left. The others cannot be taken. `/` filters.
- For an import, `ctrl+t` changes the setting for agents of what is taken, for all of it at once. It starts at `deny`. A restored account keeps its own.
- A restored account with commands is marked, since they will run on this computer.
- `ctrl+s` asks once, with the numbers: `Add 40 accounts and change 2? y/n`. An account that was changed since the list was made is left alone and reported.
- `esc` during the writing stops after the account that is being written. The line then says how many were saved.
- At the end the accounts are read again. After an import, the line says that the file still holds every password in the clear.
- **Backup:** asks for the path and then the passphrase twice, or makes one. It takes the approval that `acred backup` takes. A generated passphrase is shown until the person says that they wrote it down, and is copied only as a password is.
- A passphrase is drawn as eight bullets, whatever its length. It and the contents of the file are dropped when the view is left.
- As everywhere in the terminal UI: nothing blocks the update loop, text from the file is escaped, and no message holds a secret.
- `docs/tui.md` gets the two keys and the view. ACRED-46 says that `esc` asks before it discards; so it does here once a choice was changed.

### Tests
- For a file with one account of each kind: what is taken at first, that a different one is changed only when taken, and that `esc` before `ctrl+s` writes nothing.
- No view holds a password of the file, or a passphrase that was typed or shows its length.

### Out of scope
Export, looking for files, editing an account before it is imported (`e` does it afterwards), and showing values of the file.

## Acceptance criteria

- [x] i opens an export of another manager or a backup of acred, lists what is in it, and writes only what is taken, after one question
  Evidence: ran 9b496ea05605: mise exec -- go test -count=1 -v ./internal/cli ./internal/tui -run 'TestTUIImportWritesOnlyWhatIsTaken|TestTUIBackupAndRestore|TestFileChoicesAreAskedAbout'
- [x] An account that differs from the one here is changed only if the person takes it, and the list says which values differ without showing any
  Evidence: ran 9b496ea05605: mise exec -- go test -count=1 -v ./internal/cli -run 'TestTUIImportWritesOnlyWhatIsTaken|TestTUIBackupAndRestore'
- [x] Imported accounts are set to deny for agents unless the person changes that in the view, and restored ones keep their setting
  Evidence: ran 9b496ea05605: mise exec -- go test -count=1 -v ./internal/cli -run 'TestTUIImportWritesOnlyWhatIsTaken|TestTUIBackupAndRestore'
- [x] b writes a backup that acred restore reads, with the approval that acred backup takes
  Evidence: ran 9b496ea05605: mise exec -- go test -count=1 -v ./internal/cli -run TestTUIBackupAndRestore
- [x] No view holds a value of the file, or a typed passphrase or its length
  Evidence: ran 9b496ea05605: mise exec -- go test -count=1 -v ./internal/cli ./internal/tui -run 'TestTUIImportWritesOnlyWhatIsTaken|TestTUIBackupAndRestore|TestPassphraseIsNotDrawnOrKept'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 9b496ea05605: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 9b496ea05605: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func (Test|Fuzz)|^\+.*\.Skip(Now|f)?\(|^-.*t\.(Error|Fatal)"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 9b496ea05605: README, docs/design.md and docs/tui.md describe i and b as implemented, with their entries in the record of activity; acred tui --help names both; task ci (which runs check:format) passes on this commit.
