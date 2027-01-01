---
id: ACRED-127
title: List the accounts that can be read when one cannot
status: in-progress
type: bug
priority: medium
created: 2027-01-01T05:04:11Z
updated: 2027-01-01T06:09:11Z
---

One account or token that cannot be read makes `acred account list` and `list_accounts` fail for all the others, and with them a fill that names no account.

### Found so far
- By the worker of ACRED-125, in its tests: a damaged file of an account or a token in the file store does so. `docs/design.md` says that the whole listing fails.
- By the worker of ACRED-117, by running it: a stored account with a further field named `passkey` does so too.

### Requirements
- The accounts that can be read are listed. A person is told of each that cannot be: its name or file, why, and how to remove or mend it, and the command still ends with an error, so that a script does not take the list for the whole.
- An agent is told that there is one that cannot be read, in the words of ACRED-125, beside the list. A fill that names no account goes on only if leaving it out cannot hide that the choice is ambiguous; otherwise it is refused as now.
- A key that is missing or wrong, a store that does not answer, and a directory that is refused still fail the whole.
- No account is dropped from a list without a word. A backup still refuses.

## Acceptance criteria

- [x] With one account or token that cannot be read, acred account list shows all the others, says which cannot be read and what to do, and ends with an error
  Evidence: ran d3c7a1ea76fb: mise exec go -- go test ./internal/cli ./internal/vault ./internal/tui -run '^(TestUnreadableAccountIsNotNamedToAgent|TestFileStoreTampering|TestListNamesWhatCannotBeRead)$' -count=1 -v
- [x] list_accounts gives an agent the others and says that one cannot be read, without its name
  Evidence: ran d3c7a1ea76fb: mise exec go -- go test ./internal/cli ./internal/vault ./internal/tui -run '^(TestUnreadableAccountIsNotNamedToAgent|TestFileStoreTampering|TestListNamesWhatCannotBeRead)$' -count=1 -v
- [x] A fill that names no account is not made where the account that cannot be read might also have fitted
  Evidence: ran d3c7a1ea76fb: mise exec go -- go test ./internal/cli ./internal/vault ./internal/tui -run '^(TestUnreadableAccountIsNotNamedToAgent|TestFileStoreTampering|TestListNamesWhatCannotBeRead)$' -count=1 -v

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran d3c7a1ea76fb: mise exec -- bl heartbeat --session sup-01a2cd58-acred-127 -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran d3c7a1ea76fb: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*\.Skip"' # No test removed or skipped; assertions changed only with the contract
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed d3c7a1ea76fb: docs/design.md 'An account that cannot be read' has a row for every reader of the listing, the ACRED-46 form and the passkey holder lookup included; docs/tui.md, docs/extension-ui.md and account list --help match; no 'whole listing' wording left; README needed no change. task test:browser also passed on this commit.
