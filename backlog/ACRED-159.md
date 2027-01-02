---
id: ACRED-159
title: Test what a fill says of a form between the press and the answer of the page
status: draft
created: 2027-01-02T05:56:32Z
updated: 2027-01-02T05:56:32Z
---

Found by the verifier of the fix of ACRED-130 (7dc3500) by changing the code: the tests of fill, cdp, extension, and cli still pass if session.unheard is not cleared once the page answers, if end() in internal/fill/follow.go ignores it, so that a later page whose connection was lost counts as submitted, or if no message says that the form was submitted.

## Acceptance criteria

- [ ] Each of the three changes named in the description fails a test

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
