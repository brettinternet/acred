---
id: ACRED-165
title: Fix the links in docs/design.md that lead to no heading
status: draft
created: 2027-01-02T08:50:46Z
updated: 2027-01-02T08:50:46Z
---

Found by the audit of ACRED-141, and there before it. In docs/design.md, seven links to `#detection` should go to `#field-detection`, one to `#record-of-activity` should go to `#activity`, and one to `#the-popup-in-a-window` has no heading to go to. Nothing in `task check` looks at anchors. The links to headings in README.md and the other docs are right.

## Acceptance criteria

- [ ] Every link to a heading in README.md and docs/ leads to one that exists

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
