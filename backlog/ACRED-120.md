---
id: ACRED-120
title: Do not name an account that was denied during a call that succeeds
status: in-progress
type: bug
priority: medium
created: 2027-01-01T04:05:18Z
updated: 2027-01-01T04:36:42Z
---

ACRED-103 keeps the name of an account from an agent that did not name it, when the account is denied, renamed, or removed during the call and the call then fails. A call that succeeds still gives the name.

### Found so far
- By the verifier of ACRED-103, by trying it: deny, rename, or remove the account while its password command runs, or after the page was written. The fill completes, and the result has the alias, over MCP, in the CLI, and with `--json`. Adding a passkey and signing in with one do the same.
- An account file that is damaged during the call: the first failure withholds the name, and the next call that names none, and `list_accounts`, give it in the error of the store (file store). Main did so before ACRED-103.

### Requirements
- Settle first whether an account denied during the call should still be filled. Up to the write to the page acred can still refuse, and a refusal is the safer answer. After the write the sign-in has happened, and the result has to say so.
- What a list or a refusal does not tell an agent, a result does not tell it either, unless it named the account.
- A call by a person, and one that names the account, change nothing.

## Acceptance criteria

- [x] A fill that names no account does not name one that was denied, renamed, or removed during the call, also when it succeeds
  Evidence: ran 03e0c5a1e877: sh -c 'mise exec -- go test -count=1 -v -run "TestAccountGoneDuringAFill|TestAccountDeniedAfterTheWriteIsNotNamed|TestAccountDeniedDuringTheQuestionIsNotNamed|TestPasskeyOfADeniedAccountIsNotNamed|TestPasskeyAccountDeniedAfterTheAnswer" ./internal/fill/ ./internal/cli/ | grep -E "^(--- |ok|FAIL)"; mise exec -- go test -count=1 ./internal/fill/ ./internal/cli/'
- [x] An account denied before anything is written to the page is not filled, or docs/design.md says why it is
  Evidence: ran 03e0c5a1e877: sh -c 'mise exec -- go test -count=1 -run "TestAccountGoneDuringAFill|TestPasskeyOfADeniedAccountIsNotNamed" ./internal/fill/ && grep -q "The line is the first write to the page" docs/design.md'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 03e0c5a1e877: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 03e0c5a1e877: sh -c 'base=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only $base HEAD -- "*_test.go")" && ! git diff $base HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*\.Skip(f|Now)?\("'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 03e0c5a1e877: docs/design.md: section "An account that changes during a fill", at the end of "What agents may do with an account", states the line; tab selection, field detection, rename and --json shape text link to it; task check:format passes. README, examples, and command help make no statement the change falsifies (reviewed).
