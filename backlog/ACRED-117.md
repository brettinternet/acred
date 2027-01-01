---
id: ACRED-117
title: Hold the names of tokens to the rule for accounts
status: todo
type: bug
priority: low
created: 2027-01-01T03:38:39Z
updated: 2027-01-01T03:38:39Z
---

Two small things about names, found by the worker of ACRED-113 and left out of it.

### Found so far
- A token can be named with a hyphen first, such as `-x`, and `acred token add -x` is then refused by the parser. ACRED-113 gives the names of accounts one rule in `internal/vault/name.go`; tokens have `ValidTokenName`.
- The remedy for a stored account with a field named `passkey`, in `decodeSummary` of `internal/vault/account.go`, prints `acred account rm` without the `--store` that reaches the account.

### Requirements
- The rule for a token is as close to that for an account as it can be, in the same place. One that is stored under another name can still be used and removed.

## Acceptance criteria

- [ ] token add refuses a name that starts with a hyphen and says what a name can be; a token stored under one can be removed by the command that acred prints
- [ ] The remedy for a field named passkey reaches the store of the account

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
