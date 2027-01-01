---
id: ACRED-77
title: Export accounts for another password manager
status: in-progress
type: feature
priority: low
labels: [cli, security]
parent: ACRED-51
blocked_by: [ACRED-64, ACRED-76]
files: [internal/importer/, internal/cli/, docs/, README.md]
created: 2026-12-31T18:42:34Z
updated: 2027-01-01T07:08:39Z
---

Write every account to a file that other password managers can import.

### Intent
A person should be able to leave acred, and be able to see that before they put their accounts in it. A backup (ACRED-64) can be read by acred alone. ACRED-64 first said that nothing is written in the clear; the owner changed that on 2026-12-31.

### Decided
- `acred export <file>`, at a terminal only. Not in the terminal UI, the extension, or over MCP.
- **The JSON of a Bitwarden export, not encrypted.** Other managers import it, and it holds several sites, a TOTP secret, and named fields, which CSV does not. It is also a format that `acred import` reads (ACRED-76), so there is one description of it in the code. No other format until someone asks.
- **It is for leaving, not for keeping.** The help and the message at the end name `acred backup` for a copy to keep, which loses nothing and is encrypted.

### Found so far
- ACRED-64 builds the approval for all accounts at once, under `tui.reveal`, and the file that is never replaced and appears only when it is complete. Use both.
- A value that comes from a command is not in acred. Running every command would ask the other manager for everything, and the result would be a copy of what the person still has there.

### Requirements
- It takes the approval of `tui.reveal`, once for the whole file, as a backup does, and the line says what is different: `write all 12 accounts to a file that is not encrypted`. Under `deny`, or `confirm` with no way to ask, it is refused, and names the setting.
- Whatever the setting, it first says at the terminal that anyone who can read the file has every password and TOTP secret in it, and asks. The default is no.
- It is refused without a terminal, and so is `--json`. `-` and a file that is not a regular one are refused, so that it is not printed.
- An existing file is not replaced. The new one has mode 0600 and appears only when it is complete.
- Named fields that are secret are written as hidden, and the others as text. A TOTP secret with other than the usual digits, period, and algorithm is written as an `otpauth://` URI.
- Check how Bitwarden matches a site before writing one with a pattern, such as `https://*.preview.example.com` or any port of this machine. Never write one that would fill on more hosts than acred does without listing it.
- **What the file cannot hold is listed**, by the name of the account: values from commands, patterns that were left out or changed, and once for all of them the setting for agents and previous passwords. An account with nothing left to write is left out and listed.
- At the end it gives the path, and says to delete the file once it was imported.
- No secret is in an error or a log.
- If ACRED-58 is done, an export is one entry in the activity, with the number of accounts and no names. If it is not, ACRED-58 adds that.
- `docs/design.md` says that this is the one place where acred writes secrets in the clear, and what it means for an agent with a shell, beside what it says of `tui.reveal`.

### Tests
- An export that `acred import` reads into an empty store gives accounts with the same usernames, passwords, TOTP secrets and their settings, secret fields, and sites without patterns.
- When it is declined, at the terminal or in the dialog, and under `deny`: no secret is read and there is no file.
- An account with a command: the command does not run, is not in the file, and the account is listed.
- An existing file is left as it was.

### Out of scope
CSV, 1PUX, choosing accounts, an encrypted Bitwarden export, and deleting the file for the person.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-51, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [x] acred export writes every account to one Bitwarden JSON file, and acred import reads it back with the same usernames, passwords, TOTP secrets, and named fields
  Evidence: ran ac50de384c0f: go test ./internal/cli ./internal/vault ./internal/importer -count=1 -v -run '^(TestExportIsReadBackByImport|TestSaveValidation|TestEditKeepsWhatIsOverTheLimits|TestBitwardenWritesNothingThatParseRefuses)$'
- [x] It warns that the file is not encrypted and asks, and takes the approval for showing secrets; without both no secret is read and no file is written
  Evidence: ran ac50de384c0f: go test ./internal/cli -count=1 -v -run '^(TestExportIsReadBackByImport|TestExportRefused)$'
- [x] Everything that the file cannot hold is listed, values from commands included, and no command runs
  Evidence: ran ac50de384c0f: go test ./internal/cli -count=1 -v -run '^TestExportListsWhatTheFileCannotHoldAndRunsNoCommand$'
- [x] An existing file is never replaced, and the new one can be read by its owner only
  Evidence: ran ac50de384c0f: go test ./internal/cli -count=1 -v -run '^(TestExportIsReadBackByImport|TestExportRefused)$'
- [x] It needs a terminal, and the terminal UI, the extension, and the MCP server do not have it
  Evidence: ran ac50de384c0f: go test ./internal/cli -count=1 -v -run '^(TestExportRefused|TestOperationsOutsideTheGrant)$'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran ac50de384c0f: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran ac50de384c0f: bash -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-([^-]|$)|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed ac50de384c0f: Read the export's list, command help, README, and docs/design.md (Sites) against KeePassXC BrowserService::handleURL at e349781 and Bitwarden at 625c544: each now says how Bitwarden fills a site and that another manager may fill wider, KeePassXC on subdomains and other ports; the save limits are in design.md; task check:format passes. No real manager imported a file (Human entry of ACRED-51).
