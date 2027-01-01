---
id: ACRED-107
title: Refuse control characters in a password from every client
status: in-progress
type: bug
priority: low
blocked_by: [ACRED-64, ACRED-105]
created: 2027-01-01T01:26:36Z
updated: 2027-01-01T03:44:17Z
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
  Evidence: ran 11b35be62a72: sh -c 'mise exec -- go test -count=1 ./internal/vault ./internal/cli -run "^(TestSaveValidation|TestAccountAddAsks|TestUsernamesAreForPeople|TestExtensionSaveRefusesArguments|TestBackupKeepsWhatASaveWouldNowRefuse)\$" && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v ./internal/e2e -run "^TestPersonAddsFields\$" | grep -e "--- PASS: TestPersonAddsFields"' # save_account, extension host save, and terminal prompt refuse; the popup refuses a dropped or inserted line break in the password and a secret field and takes none of it (browser case ran)

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 11b35be62a72: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 11b35be62a72: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*t\.Skip"' # tests gain lines, apart from one comment and one fixture value; none removed or skipped
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 11b35be62a72: mise exec -- task check:format # docs/design.md and docs/extension-ui.md describe the refusal as implemented; no README or help text states otherwise
