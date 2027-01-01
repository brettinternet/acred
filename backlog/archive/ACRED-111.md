---
id: ACRED-111
title: Let acred token rm remove a damaged token file
status: todo
type: bug
priority: low
created: 2027-01-01T02:05:30Z
updated: 2027-01-01T02:05:30Z
---

acred token rm says that there is no such token, or that it cannot be read, when the file of the token is damaged. The person has to delete the file by hand.

### Found so far
- Handed off by ACRED-105 (5e9562d) and seen in its first check. acred account rm removes a damaged account, as the file is named for the account.

## Acceptance criteria

- [ ] acred token rm NAME removes the file of a damaged token, as acred account rm does for an account

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
