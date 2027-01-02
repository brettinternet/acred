---
id: ACRED-166
title: Correct two small things in docs/tui.md
status: draft
labels: [docs]
created: 2027-01-02T08:56:38Z
updated: 2027-01-02T08:56:38Z
---

Seen by the verifier of ACRED-141 at 40fb175.

- "An account": the drawing shows a Previous row, but its label column is narrower than the program draws it where there are previous passwords.
- "Each account stays in its part" after a change: a renamed account counts as new, so it can change part where its tab opened or closed since the list was last put in order. Read in the code, not reproduced.

## Acceptance criteria

- [ ] The drawing of an account and the sentence on parts after a change match the program

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
