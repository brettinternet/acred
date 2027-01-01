---
id: ACRED-95
title: Quote a name with hidden characters in account list
status: in-progress
type: bug
priority: low
labels: [cli, security]
parent: ACRED-51
created: 2026-12-31T23:10:52Z
updated: 2027-01-01T03:46:27Z
---

A name of an account from an earlier build may hold an invisible direction mark. `acred account list` prints it raw, so it can read as another name.

### Found so far
- Seen by the worker of ACRED-88. `listAccounts` in `internal/cli/account.go` quotes such a username by `hidesCharacters`, and `listedFields` such a value, but the NAME column is printed as it is.
- New names may not hold such characters, so only an older item, or one that something else wrote, has one.
- Look at the other places where a command prints the name of an account, such as `account check` and `doctor`.

## Acceptance criteria

- [x] A name that holds U+202E is quoted wherever a command prints it as text, and an ordinary name is not; --json is unchanged
  Evidence: ran 15287b416d60: mise exec -- go test -count=1 ./internal/cli ./internal/vault -run 'HiddenName|ShellQuoteOfHidden|BackupKeepsWhatASave|AccountCheck|ReportAcredError' -v # Tests: a stored name with U+202E is quoted by account list and check, in failure details and in advised commands; --json gives it as it is; restore and list quote a zero width space; ShellQuote reads back in bash.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran e3410b0bebec: /Users/brett/.zinit/plugins/mise/mise/bin/mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 15287b416d60: bash -c 'removed=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" "extension/*.test.ts" | grep -E "^-([^-]|$)|^\+.*t\.Skip" || true); test -z "$removed"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 15287b416d60: mise exec -- task check:format # docs/design.md states how a hidden name is printed; extension/ui.ts comment names the moved function; README and command help make no statement this changes. task check:format passes.
