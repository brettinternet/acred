---
id: ACRED-110
title: Refuse a password with control characters wherever it is saved
status: todo
type: bug
priority: low
created: 2027-01-01T02:05:30Z
updated: 2027-01-01T02:05:30Z
---

A password with a tab or a line break is refused at the terminal, but save_account and the extension save it.

### Found so far
- By reading, in the second round of ACRED-105 (5e9562d): the prompts of acred account add refuse a control character in a password; internal/vault has the same rule for a username, a further field, and a token, but none for a password.

### Requirements
- One rule in internal/vault for a new or changed password, by which the terminal, acred mcp, the extension, and the terminal UI all go. An account that is stored already still fills, and is backed up and restored.

## Acceptance criteria

- [ ] save_account and the popup refuse a password with a control character, with a reason that does not repeat it
- [ ] An account stored with such a password still fills

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
