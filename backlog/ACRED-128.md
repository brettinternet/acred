---
id: ACRED-128
title: Say how to give a command a name that starts with a hyphen
status: todo
type: bug
priority: low
created: 2027-01-01T05:04:11Z
updated: 2027-01-01T05:04:11Z
---

`acred token rm -x` says that there is no such option, and not that a name that starts with a hyphen goes after `--`. The help of `token rm` says it, and since ACRED-117 `token add -x` says what a name can be.

### Found so far
- By the worker of ACRED-117, by running it. Look whether `account rm`, `account edit`, and `fill` are the same.

## Acceptance criteria

- [ ] A command on a stored account or token whose name starts with a hyphen, given without --, says to put it after --

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
