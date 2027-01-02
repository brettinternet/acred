---
id: ACRED-147
title: Show what agents may do in the terminal UI's account list
status: todo
type: feature
priority: medium
labels: [cli]
parent: ACRED-141
refs: [docs/tui.md]
files: [internal/tui/view.go, internal/tui/tui.go, docs/tui.md, docs/design.md]
created: 2027-01-02T03:55:07Z
updated: 2027-01-02T03:55:07Z
---

Replace the FIELDS column with AGENTS: `allow`, `confirm`, or `deny`.

### Intent
Which accounts an agent may use is what sets acred apart from another password manager, and the list does not say it. `acred account list` does. The fields are in the two lines below the list, and in the account.

### Requirements
- The setting is `AccountSummary.Agents`, which the list already has. `allow`, the default, is faint, and the other two are plain text. None is drawn as a failure.
- As the window narrows, SITE shrinks first, then USERNAME goes, and then AGENTS, which is still there at 80 columns. NAME stays.
- `/` finds an account by it too: `deny` leaves those that agents may not use.
- The fields of the selected account are still named below the list.

## Acceptance criteria

- [ ] The list shows allow, confirm, or deny for each account at 80 columns and wider
- [ ] Filtering by deny leaves the accounts that agents may not use
- [ ] docs/tui.md and docs/design.md describe the columns

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
