---
id: ACRED-64
title: Back up and restore accounts in an encrypted file
status: in-progress
type: feature
priority: medium
labels: [cli, security, keychain]
parent: ACRED-51
blocked_by: [ACRED-45]
files: [internal/backup/, internal/cli/, internal/vault/, docs/, README.md]
created: 2026-12-31T18:05:40Z
updated: 2027-01-01T02:31:34Z
---

Write every account to one encrypted file, and bring them back from it, on this machine or another.

### Intent
Accounts in the macOS keychain never leave the Mac they were saved on. That is right for a copy that nobody asked for, but a lost Mac then loses every password that acred generated and every TOTP secret. It is also the only way to a new machine or another store.

### Decided
- `acred backup <file>` and `acred restore <file>`, at a terminal only.
- A passphrase, typed twice. The key comes from it by Argon2id, with a random salt, and the contents are sealed with AES-256-GCM. No asymmetric cryptography is used, so the 256-bit key and cipher are all that matters against a quantum computer.
- One file with everything, or nothing. It is always encrypted. A file for another manager, which is not, is `acred export` (ACRED-77).
- At the command line first. ACRED-78 offers both in the terminal UI, so what a restore will change is worked out apart from the command that asks about it. The extension gets neither, as ACRED-79 says.

### Found so far
- `vault.Store` gives each item as two opaque values, the metadata and the secret. Keep both as they are, so that a backup holds whatever later builds add, previous passwords included. A restore goes through `vault` and its checks, and not straight into the store.
- Argon2id is in `golang.org/x/crypto`, which would be a new dependency. The standard library has only PBKDF2, which is far weaker against graphics cards. Use Argon2id with at least 64 MiB, and put its parameters in the file so that they can be raised.
- `internal/vault/store_file.go` has a sealed format with the header as associated data, and an atomic write. Use the same way of doing both.
- A backup hands out every secret at once, seeds too, which nothing else does. ACRED-45 has the approval and the setting for showing one.

### Requirements
- **Backup:** takes the approval of `tui.reveal`, once for the whole file: `write all 12 accounts to a backup`. Under `deny`, or `confirm` with no way to ask, it is refused, and names the setting. It is refused without a terminal, and so is `--json`.
- The passphrase has at least 12 characters, or acred makes one of 6 random words if none is typed, and shows it once. It is never an argument, a variable, or in a log.
- An existing file is not replaced. The new one has mode 0600 and appears only when it is complete.
- **Restore:** lists what is in the file before it writes: the name, the sites, and whether it is new, the same, or different here. Accounts that are new are added after one question. For each that differs, ask, and keep the one that is here by default.
- A restored account is as it was, commands and its setting for agents included. Where that lets agents do more than the account here does, the list says so. The list marks those with commands, since they will run on this machine.
- A wrong passphrase and a damaged file give one error, which does not say which. Nothing is written.
- A newer format than this build knows is refused, with a hint to update. The export of another manager is refused, and names `acred import` (ACRED-76) once it exists.
- If ACRED-58 is done, a backup and a restore are one entry each in the activity, with the number of accounts and no names. If it is not, ACRED-58 adds that.
- `docs/design.md` gives the format, and says that the file is as safe as its passphrase, that it holds the TOTP secrets, and that it says from the outside only that it is acred's.
- README says to make one, since items in the macOS keychain are marked for this device only and do not move to another Mac.

### Tests
- A backup from one store restored into another gives equal accounts, with every kind of value.
- One changed byte anywhere, a file cut short, and a wrong passphrase: each is refused, and the store is as it was.
- A file whose parameters ask for absurd memory is refused before any is taken.
- The file holds no name, site, or username in the clear.

### Out of scope
Backups on a schedule, syncing, importing from other managers (ACRED-76), exporting for them (ACRED-77), choosing accounts, and changing a passphrase.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-51, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [x] acred backup writes every account to one encrypted file, and acred restore brings them all back into any store, on another machine too
  Evidence: ran e5d0620afdaf: mise exec go -- go test -count=1 -run '^(TestBackupRestoresEveryValueIntoAnotherStore|TestBackupKeepsWhatASaveWouldNowRefuse|TestNoBackupHoldsACommandThatCannotBeApproved|TestBackupPassesOverADamagedToken|TestRestoreTakesDocumentsAsDocumented|TestRestoreAsksBeforeAgentsGetAWholeWebsite)$' ./internal/cli/
- [x] Names, sites, and usernames are not readable in the file
  Evidence: ran e5d0620afdaf: mise exec go -- go test -count=1 -run '^(TestBackupRestoresEveryValueIntoAnotherStore)$' ./internal/cli/
- [x] A restore shows what it will change and replaces nothing without asking for that account
  Evidence: ran e5d0620afdaf: mise exec go -- go test -count=1 -run '^(TestRestoreAsksBeforeItReplaces|TestRestoreSaysWhatItWroteBeforeAFailure|TestBackupHoldsNoTokenAndRestoreAsksForCommands|TestNoBackupHoldsACommandThatCannotBeApproved|TestRestoreAsksBeforeAgentsGetAWholeWebsite)$' ./internal/cli/
- [x] A wrong passphrase or a changed file writes nothing
  Evidence: ran e5d0620afdaf: mise exec go -- go test -count=1 -run '^(TestRestoreRefusesADamagedFile)$' ./internal/cli/
- [x] A backup takes the approval for showing secrets, needs a terminal, and is not available to the MCP server or the extension
  Evidence: ran e5d0620afdaf: sh -c 'mise exec go -- go test -count=1 -run "^(TestBackupRefused|TestBackupRestoresEveryValueIntoAnotherStore)\$" ./internal/cli/ || exit 1; grep -ril backup internal/extension internal/cli/person.go internal/cli/native_host.go internal/cli/mcp.go internal/cli/mcp_save.go internal/cli/mcp_tool.go extension/*.ts; test $? -eq 1'
- [x] docs/design.md gives the format and what it protects, and README says why to make one
  Evidence: ran e5d0620afdaf: sh -c 'mise exec go -- go test -count=1 -run "^TestRestoreTakesDocumentsAsDocumented\$" ./internal/cli/ && grep -q "^#### Passkey keys" docs/design.md && grep -q "RFC 9881" docs/design.md && grep -q "^| \`match\`" docs/design.md && grep -q "^### Format" docs/design.md && grep -q "The file is as safe as its passphrase" docs/design.md && grep -q "^## Back up your accounts" README.md'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran e5d0620afdaf: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran e5d0620afdaf: sh -c 'b=$(git merge-base acred-56-whole-website HEAD) && test -z "$(git diff --diff-filter=D --name-only $b HEAD)" && test -z "$(git diff --numstat $b HEAD -- "*_test.go" | awk "\$2 != 0")" && test -z "$(git diff $b HEAD -- "*_test.go" | grep "^+.*t[.]Skip")"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed e5d0620afdaf: One reviewer pass over the choice-of-site handling and the merge onto ACRED-56: five findings (two ways a restore could leave an account out, one via an agent-added site, two doc sentences). Fixed in 9732acd or described in design.md; the fixes were checked by tests, not by a second pass.
