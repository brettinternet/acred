---
id: ACRED-107
title: Refuse control characters in a password from every client
status: todo
type: bug
priority: low
blocked_by: [ACRED-64, ACRED-105]
created: 2027-01-01T01:26:36Z
updated: 2027-01-01T01:26:36Z
---

The extension and `save_account` accept a password that holds a control character, such as a tab or a line break. The prompts at the terminal refuse one.

### Found so far
- By the worker of ACRED-105: `vault.Account.Validate` checks the username and the further fields, and not the password.
- A field of a page drops a line break, so such a password is filled as another one.

### Requirements
- The check is in one place, for every client, and the message says what is wrong without repeating the value.
- An account that holds one already still reads, fills, and is backed up, by the rule of reading in `docs/design.md` (ACRED-64).

## Acceptance criteria

- [ ] save_account, the extension, and the terminal each refuse a password with a control character, with a reason

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
