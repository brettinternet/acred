---
id: ACRED-131
title: Say when an edit drops an account's tokens
status: todo
type: bug
priority: low
blocked_by: [ACRED-126, ACRED-49]
created: 2027-01-01T06:14:07Z
updated: 2027-01-01T06:14:07Z
---

An edit says of every value what a save does with it, but not of the account's tokens.

### Found so far
- By the verifier of ACRED-126, from reading: in the terminal UI, where a typed value replaces an account's last command, the tokens that the account names (`--token`) go with it, and no row says so. The same with `e` and with the offer of the existing account.

### Requirements
- "Each row says what a save does with it, so nothing is removed unsaid", as `docs/design.md` has it, holds for tokens too. Show the tokens only where the save removes them, or as the edit in the popup (ACRED-49) does if it shows them. No new helper text.

## Acceptance criteria

- [ ] An edit that removes the tokens an account names says so before it is saved, in the terminal UI and, where it can happen there, in the popup

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
