---
id: ACRED-164
title: Mark the open account in the list after an edit, before the store is read
status: draft
labels: [cli]
created: 2027-01-02T08:45:30Z
updated: 2027-01-02T08:45:30Z
---

Seen by the verifier of ACRED-145 at 9b0bd49, from the code and not reproduced: after an edit from an open account, until the store is read again, the list beside the pane can mark another row with ›, where the account was renamed or the filter does not keep it. No secret is involved, and `u`, `p`, and `t` still act on the open account.

Where: internal/tui/account.go, pane.go, and view.go.

## Acceptance criteria

- [ ] After a rename from the pane, the list marks no account but the open one at any moment

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
