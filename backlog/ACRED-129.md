---
id: ACRED-129
title: Check the other accounts when one does not open
status: done
type: bug
priority: low
created: 2027-01-01T05:30:06Z
updated: 2027-01-02T03:59:16Z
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
  Evidence: ran c7723d2804b9: sh -c 'mise exec -- go test -count=1 -v -run "^TestAccountCheckPastWhatDoesNotOpen\$" ./internal/cli | grep -- "^--- PASS: TestAccountCheckPastWhatDoesNotOpen"'
- [x] A file store whose directory cannot be searched is refused once, with what to do
  Evidence: ran c7723d2804b9: sh -c 'mise exec -- go test -count=1 -v -run "^TestFileStoreDirectoryNotSearchable\$" ./internal/vault | grep -- "^--- PASS: TestFileStoreDirectoryNotSearchable"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c7723d2804b9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c7723d2804b9: sh -c 'n=$(git diff --numstat e17e44f^1 e17e44f -- "*_test.go" | awk "{s+=\$2; a+=\$1} END {print s+0 \" \" (a>0)}"); echo "$n"; test "$n" = "0 1"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran b6e5e8a8704f: mise exec -- task check:format # docs/design.md (unreadable accounts, account check, store directory, doctor table) and account check help updated; README needs no change.
