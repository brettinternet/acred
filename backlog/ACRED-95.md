---
id: ACRED-95
title: Quote a name with hidden characters in account list
status: todo
type: bug
priority: low
labels: [cli, security]
parent: ACRED-51
created: 2026-12-31T23:10:52Z
updated: 2026-12-31T23:10:52Z
---

A name of an account from an earlier build may hold an invisible direction mark. `acred account list` prints it raw, so it can read as another name.

### Found so far
- Seen by the worker of ACRED-88. `listAccounts` in `internal/cli/account.go` quotes such a username by `hidesCharacters`, and `listedFields` such a value, but the NAME column is printed as it is.
- New names may not hold such characters, so only an older item, or one that something else wrote, has one.
- Look at the other places where a command prints the name of an account, such as `account check` and `doctor`.

## Acceptance criteria

- [ ] A name that holds U+202E is quoted wherever a command prints it as text, and an ordinary name is not; --json is unchanged

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
