---
id: ACRED-107
title: Refuse control characters in a password from every client
status: in-progress
type: bug
priority: low
blocked_by: [ACRED-64, ACRED-105]
created: 2027-01-01T01:26:36Z
updated: 2027-01-01T03:25:58Z
---

The extension and `save_account` accept a password that holds a control character, such as a tab or a line break. The prompts at the terminal refuse one.

### Found so far
- By the worker of ACRED-105: `vault.Account.Validate` checks the username and the further fields, and not the password.
- A field of a page drops a line break, so such a password is filled as another one.

### Requirements
- The check is in one place, for every client, and the message says what is wrong without repeating the value.
- An account that holds one already still reads, fills, and is backed up, by the rule of reading in `docs/design.md` (ACRED-64).

## Acceptance criteria

- [x] save_account, the extension, and the terminal each refuse a password with a control character, with a reason
  Evidence: ran ee68bd0567a6: sh -c 'mise exec -- go test -count=1 -v ./internal/vault ./internal/cli -run "^(TestSaveValidation|TestAccountAddAsks|TestUsernamesAreForPeople|TestExtensionSaveRefusesArguments|TestBackupKeepsWhatASaveWouldNowRefuse)$" | grep -E "^(=== RUN|--- |ok|FAIL|PASS)" ; mise exec -- go test -count=1 ./internal/vault ./internal/cli -run "^(TestSaveValidation|TestAccountAddAsks|TestUsernamesAreForPeople|TestExtensionSaveRefusesArguments|TestBackupKeepsWhatASaveWouldNowRefuse)$"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran ee68bd0567a6: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran ee68bd0567a6: sh -c 'b=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only $b HEAD -- "*_test.go")" && ! git diff $b HEAD -- "*_test.go" | grep -E "^\+.*\.Skip(Now|f)?\(|^\+//go:build|^-.*(func (Test|Fuzz)|t\.(Error|Fatal)|\.run\(|wants\()" && git diff --numstat $b HEAD -- "*_test.go"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran ee68bd0567a6: mise exec -- task check:format # docs/design.md states the rule on saving and that a stored one is read, filled, and backed up; no README or help text states otherwise
