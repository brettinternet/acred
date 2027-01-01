---
id: ACRED-117
title: Hold the names of tokens to the rule for accounts
status: in-progress
type: bug
priority: low
created: 2027-01-01T03:38:39Z
updated: 2027-01-01T05:03:11Z
---

Small things about names, found by the worker of ACRED-113 and the verifier of ACRED-95, and left out of both.

### Found so far
- A token can be named with a hyphen first, such as `-x`, and `acred token add -x` is then refused by the parser. ACRED-113 gives the names of accounts one rule in `internal/vault/name.go`; tokens have `ValidTokenName`.
- The remedy for a stored account with a field named `passkey`, in `decodeSummary` of `internal/vault/account.go`, prints `acred account rm` without the `--store` that reaches the account.
- By the verifier of ACRED-95, by running them: for an item that something other than acred stored under an odd name, acred prints a command that it then refuses. `acred account add $'zz\342\200\256yy' --site …` in the advice of `origin_not_allowed` (`notOnSite` in `internal/fill/fill.go`), which a name with invisible characters cannot be given to; `acred token add $'tt\342\200\256yy'` where a token is not saved or cannot be read (`internal/vault/token.go`); and `acred account rm` for a name with a tab or DEL (`decodeSummary`), which says that no account has that name. `remedied` in `internal/vault/items.go` already says that no command reaches such a name.

### Requirements
- The rule for a token is as close to that for an account as it can be, in the same place. One that is stored under another name can still be used and removed.
- acred prints no command that it refuses. Where none works, it says what does, or that no command reaches the item.

## Acceptance criteria

- [x] token add refuses a name that starts with a hyphen and says what a name can be; a token stored under one can be removed by the command that acred prints
  Evidence: ran 253ab724901c: sh -c 'mise exec -- go test -count=1 -v ./internal/cli -run "^TestCommandsPrintedForRefusedNames$" | grep -e "--- PASS: TestCommandsPrintedForRefusedNames"'
- [x] The remedy for a field named passkey reaches the store of the account
  Evidence: ran 253ab724901c: sh -c 'mise exec -- go test -count=1 -v ./internal/cli -run "^TestCommandsPrintedForRefusedNames$" | grep -e "--- PASS: TestCommandsPrintedForRefusedNames"'
- [x] For an account or token stored under a name that acred refuses, no command is printed that acred then refuses
  Evidence: ran 253ab724901c: sh -c 'mise exec -- go test -count=1 -v ./internal/cli -run "^TestCommandsPrintedForRefusedNames$" | grep -e "--- PASS: TestCommandsPrintedForRefusedNames"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 253ab724901c: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 253ab724901c: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^[+].*t[.]Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 253ab724901c: Read the diff against docs/design.md (Names, Tokens, item fields updated), README, and token add/rm help; describes implemented behavior only; task check:format passes
