---
id: ACRED-163
title: Keep the reorder of R when a save ends during its store read
status: draft
labels: [cli]
created: 2027-01-02T08:28:58Z
updated: 2027-01-02T08:28:58Z
---

Seen by the verifier of ACRED-146 at 2aad20d, in the model with the overlap forced: when a save or a removal ends while the store read that `R` started is still running, the order that `R` asked for is dropped, and the accounts with an open tab are not put first until the next `R` or fill. It needs a slow store. No row moves and nothing is filled wrongly.

Where: internal/tui/parts.go and the handling of store reads in internal/tui/tui.go.

## Acceptance criteria

- [ ] A save or removal that ends while the store read of R runs still leaves the list in order once the reads are done

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
