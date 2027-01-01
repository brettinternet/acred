---
id: ACRED-106
title: Say exactly when a page that blocks keeps what was filled
status: in-progress
type: docs
priority: low
created: 2027-01-01T01:13:01Z
updated: 2027-01-01T05:23:34Z
---

Small inaccuracies that the third verification of ACRED-92 at e81e7af found in the documents and the help.

### Found so far
- `docs/design.md`, terminal UI: "has ended and cleared what it wrote" says too much when a dialog blocks the page. Cleanup, which it links to, says that such a page may keep the values.
- `docs/design.md`, the paragraph on dialogs: "first tries to clear" leaves out the exception that Cleanup gives, of a page that submitted by itself.
- The help of the CLI: "values stay in the page" holds only for a fill that ends without an error.
- To look into, the same before ACRED-92: in a probe, a fill by a person of `username` and `new-password`, without submit, on a sign-up form was refused with "no username field". Find out whether the form or acred was wrong, and file a task of its own if it is acred.

## Acceptance criteria

- [ ] docs/design.md and the help say the same as Cleanup about when values stay in the page
- [ ] The refusal "no username field" on a sign-up form is explained in the handoff, or filed

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
