---
id: ACRED-93
title: Keep the popup open when the extension stops before a fill starts
status: todo
type: bug
priority: medium
labels: [extension]
created: 2026-12-31T22:17:12Z
updated: 2026-12-31T22:17:12Z
---

The popup can close as if a fill succeeded when none ran, and one failure says more than it should.

### Found so far
Read by the verifier of ACRED-41, not reproduced.
- In `extension/popup.ts`, the click on an account ignores the error that `send({ op: "fill" })` returns when the worker stops before it answers. `follow()` then reaches a new worker, which says that nothing runs and nothing failed, and the popup closes, which is how it shows success. Before ACRED-41 the popup stayed open.
- In `extension/person.ts`, a fill that fails unexpectedly before the host is asked says that values may still be in the page, though none were written.

## Acceptance criteria

- [ ] When the worker stops before it answers a fill, the popup stays open and shows an error
- [ ] A fill that fails before acred is asked does not say that values may be in the page

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
