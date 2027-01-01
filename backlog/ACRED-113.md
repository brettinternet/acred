---
id: ACRED-113
title: Refuse an account name that later gets in the way
status: in-progress
type: bug
priority: low
created: 2027-01-01T02:56:40Z
updated: 2027-01-01T03:20:20Z
---

Two names are taken that make trouble later. Both found by the last verifier of ACRED-64.

### Found so far
- `account add` takes a name that starts with `-`, such as `-work`. A command that acred prints for it, such as `acred account edit '-...' --name short`, fails with "flag provided but not defined".
- `account edit --name` takes a long or non-ASCII name for an account that agents may use on a whole website. The next `acred backup` stops at it and says what to do, which works. The same rename is refused for an account with a command.

### Requirements
- One rule for what a name can be, in one place, for every way to give one. The file of a backup too.
- An account that already has such a name stays usable and can be renamed.

## Acceptance criteria

- [ ] add, rename, save, and restore refuse a name that starts with a hyphen, saying what a name can be, and every command that acred prints for an account runs as printed
- [ ] A rename to a name that stops the next backup is refused, or docs/design.md says why not

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
