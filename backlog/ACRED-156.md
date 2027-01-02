---
id: ACRED-156
title: Do not answer a late tab menu over another selected account
status: draft
created: 2027-01-02T04:22:43Z
updated: 2027-01-02T04:22:43Z
---

Found by the verifier of ACRED-142 at c8d7b5c; older than that change. On the list of the terminal UI, f on one account and then a move to another before the fill finds several tabs: the menu of tabs comes up for the first account while the second is selected, and enter, which opens an account on the list since ACRED-142, fills the first. filled in internal/tui/fill.go.

## Acceptance criteria

- [ ] After the selection has moved, enter never fills the account that was left without the menu saying plainly which account it is for

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
