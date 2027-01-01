---
id: ACRED-114
title: Do not name a field that was given again when replacing an account
status: todo
type: bug
priority: low
created: 2027-01-01T02:56:40Z
updated: 2027-01-01T02:56:40Z
---

Two small things about the questions of `account add`, found by the last verifier of ACRED-56.

### Found so far
- `account add work --site URL --field tenant=acme2` asks `Everything you do not give again is removed, including the field "tenant"`, and y saves the new `tenant`. True by the rule, but it reads as if it were lost. The same may hold for `--totp-command`.
- `docs/design.md` says that declining exits with status 1 and changes nothing. That holds for a replacement by name. Declining the offer of a second copy goes on to save the second one.

## Acceptance criteria

- [ ] The question of account add leaves out what the command line gives again, and docs/design.md says what declining the offer of a second copy does

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
