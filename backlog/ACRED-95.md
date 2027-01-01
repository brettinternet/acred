---
id: ACRED-95
title: Quote a name with hidden characters in account list
status: done
type: bug
priority: low
labels: [cli, security]
parent: ACRED-51
created: 2026-12-31T23:10:52Z
updated: 2027-01-01T04:38:52Z
---

A name of an account from an earlier build may hold an invisible direction mark. `acred account list` prints it raw, so it can read as another name.

### Found so far
- Seen by the worker of ACRED-88. `listAccounts` in `internal/cli/account.go` quotes such a username by `hidesCharacters`, and `listedFields` such a value, but the NAME column is printed as it is.
- New names may not hold such characters, so only an older item, or one that something else wrote, has one.
- Look at the other places where a command prints the name of an account, such as `account check` and `doctor`.

## Acceptance criteria

- [x] A name that holds U+202E is quoted wherever a command prints it as text, and an ordinary name is not; --json is unchanged
  Evidence: ran 0e76a5e78bc4: mise exec -- go test -count=1 ./internal/cli ./internal/vault -run 'HiddenName|ShellQuoteOfHidden|BackupKeepsWhatASave|AccountCheck|ReportAcredError' -v # The verifier of e3410b0 also compared 583 runs of commands with the merge base, over six hidden characters and ordinary names.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 0e76a5e78bc4: /Users/brett/.zinit/plugins/mise/mise/bin/mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 0e76a5e78bc4: bash -c 'set -e; base=$(git merge-base main HEAD); removed=$(git diff "$base" HEAD -- "*_test.go" "extension/*.test.ts" | grep -E "^-([^-]|$)|^\+.*t\.Skip" || true); test -z "$removed"; test -z "$(git diff --diff-filter=D --name-only "$base" HEAD)"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 0e76a5e78bc4: mise exec -- task check:format # Independent: design.md sentence checked against command output (text and advice); README and help unchanged; TUI escapes without quotes, as design.md says for the terminal UI
