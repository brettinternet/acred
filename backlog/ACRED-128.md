---
id: ACRED-128
title: Say how to give a command a name that starts with a hyphen
status: in-progress
type: bug
priority: low
created: 2027-01-01T05:04:11Z
updated: 2027-01-01T05:17:54Z
---

`acred token rm -x` says that there is no such option, and not that a name that starts with a hyphen goes after `--`. The help of `token rm` says it, and since ACRED-117 `token add -x` says what a name can be.

### Found so far
- By the worker of ACRED-117, by running it. Look whether `account rm`, `account edit`, and `fill` are the same.

## Acceptance criteria

- [x] A command on a stored account or token whose name starts with a hyphen, given without --, says to put it after --
  Evidence: ran 1e572de4de82: mise exec -- go test ./internal/cli -run TestHyphenNameHint -count=1 -v

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 1e572de4de82: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 1e572de4de82: sh -c 'b=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only $b HEAD -- "*_test.go")" && ! git diff $b HEAD -- "*_test.go" | grep -E "^-[^-]|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 1e572de4de82: Read README, docs, and help for hyphen and unknown-option statements; only docs/design.md (Names) needed the hint added, and token rm help already says a hyphen name goes after --
