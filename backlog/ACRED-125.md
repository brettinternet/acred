---
id: ACRED-125
title: Do not tell an agent the name of a damaged account
status: in-progress
type: bug
priority: low
created: 2027-01-01T04:37:28Z
updated: 2027-01-01T04:58:38Z
---

With the file store, an agent is told the name of an account whose file is damaged, whatever its setting for agents, since the setting is in the part that cannot be read.

### Found so far
- By the worker of ACRED-120, from ACRED-103: the error of the store names the account and its file in `list_accounts` and in a fill that names no account. Older than both.
- `damaged()` in `internal/vault/store_file.go` makes the message for people and for agents. It is reached through `ListOf` and `undecodable`, which do not know who asks.

### Requirements
- A person still gets the name, the path, and the command that removes the account.
- An agent that gave the name may have it repeated. One that did not is told that an account cannot be read and that the person can find out which with `acred account list`, if that command does say so.
- Say in `docs/design.md` what an agent learns of an account that cannot be read.

## Acceptance criteria

- [x] With the file store, list_accounts and a fill that names no account do not give an agent the name or the file of an account that cannot be read
  Evidence: ran dc87d6b0e57e: mise exec -- go test ./internal/cli -run '^TestUnreadableAccountIsNotNamedToAgent$' -count=1 -v
- [x] A person is still told which account it is and how to remove it
  Evidence: ran dc87d6b0e57e: mise exec -- go test ./internal/cli -run '^(TestUnreadableAccountIsNotNamedToAgent|TestDoctorUnreadableAccount)$' -count=1 -v

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran dc87d6b0e57e: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran dc87d6b0e57e: sh -c 'test -z "$(git diff --diff-filter=DMR --name-only "$(git merge-base main HEAD)" HEAD -- "*_test.go")"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed dc87d6b0e57e: Read README, docs/ and help for statements about damaged or unreadable accounts: docs/design.md states what an agent and a person are told (new paragraph under What agents may do), and the two sentences about the file store and --account are corrected; README and help made no claim the change affects. task check:format passes in task ci.
