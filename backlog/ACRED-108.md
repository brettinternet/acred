---
id: ACRED-108
title: Let token rm remove a damaged token
status: todo
type: bug
priority: low
blocked_by: [ACRED-105]
created: 2027-01-01T01:26:36Z
updated: 2027-01-01T01:26:36Z
---

`acred token rm <name>` fails on a token file of the file store that is damaged, and its error says to delete the file. `acred account rm` removes a damaged account.

### Found so far
- By the worker of ACRED-105: `removeToken` in `internal/cli/token.go` reads the metadata first, to say that there is no such token. `Delete` of the file store needs no key and takes a damaged file.

## Acceptance criteria

- [ ] acred token rm removes a damaged token by its name, and still says when there is none

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
