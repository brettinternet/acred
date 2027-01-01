---
id: ACRED-129
title: Check the other accounts when one does not open
status: in-progress
type: bug
priority: low
created: 2027-01-01T05:30:06Z
updated: 2027-01-01T06:31:44Z
---

Two cases in which one bad item, or one bad setting, is still reported as more or less than it is. ACRED-127 settled how a listing reports an item that cannot be read.

### Found so far
By the worker of ACRED-127:
- `acred account check` with no name stops for every account at the first whose secret or token does not open, for example after a changed file or with another key. The others are not checked.
- File store: a directory that its owner may not search (mode 0600 or 0400) passes the check of the directory, so every file in it is reported as an account that cannot be read, where the directory is what to mend.

### Requirements
- `account check` reports that account and goes on, in the words and the JSON of ACRED-127, and exits with status 1. A key that is missing or wrong for all of them is said once.
- The directory is refused once, with the command that mends it.

## Acceptance criteria

- [x] acred account check with no name checks the other accounts when the secret or token of one does not open, says which, and exits with status 1
  Evidence: ran 4d669e7bb8f6: mise exec go -- go test -count=1 -run TestAccountCheck ./internal/cli # Also run by hand with a file store under a temp HOME: a broken seal is reported as unreadable with exit 1; another key is said once for 3 accounts.
- [x] A file store whose directory cannot be searched is refused once, with what to do
  Evidence: ran 4d669e7bb8f6: mise exec go -- go test -count=1 -run TestFileStoreDirectory ./internal/vault # By hand at modes 0600 and 0400: account list/check/add/edit/rm, token add/list/rm, backup, restore, fill, mcp list_accounts, tui, and doctor each refuse once and name chmod 700.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 4d669e7bb8f6: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 4d669e7bb8f6: sh -c 'test "$(git diff --numstat "$(git merge-base main HEAD)" HEAD -- "*_test.go" | awk "{s+=\$2} END {print s+0}")" = 0' # Only additions to test files; the one new skip is for root, in a new test.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 4d669e7bb8f6: mise exec -- task check:format # docs/design.md (unreadable accounts, account check, store directory, doctor table) and account check help updated; README needs no change.
