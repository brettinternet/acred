---
id: ACRED-128
title: Say how to give a command a name that starts with a hyphen
status: done
type: bug
priority: low
created: 2027-01-01T05:04:11Z
updated: 2027-01-02T15:28:04Z
---

`acred token rm -x` says that there is no such option, and not that a name that starts with a hyphen goes after `--`. The help of `token rm` says it, and since ACRED-117 `token add -x` says what a name can be.

### Found so far
- By the worker of ACRED-117, by running it. Look whether `account rm`, `account edit`, and `fill` are the same.

## Acceptance criteria

- [x] A command on a stored account or token whose name starts with a hyphen and is not an option of that command, given without --, says to put it after --
  Evidence: ran 07abe157b944: bash -c 'mise exec -- go test -count=1 -v ./internal/cli -run "^TestHyphenNameHint$" | grep -- "^--- PASS: TestHyphenNameHint"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c7723d2804b9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c7723d2804b9: sh -c 'o=$(git diff 7c7ae2d^1 7c7ae2d -- "*_test.go") && ! echo "$o" | grep -E "^-[^-]|^[+].*[.]Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed c46b8dc04072: Read by the supervisor at 1e572de: the sentence in Names of docs/design.md against root.go.
