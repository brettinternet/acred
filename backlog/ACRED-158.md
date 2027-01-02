---
id: ACRED-158
title: Drop the paging keys that the action list and the picker never get
status: draft
created: 2027-01-02T05:03:02Z
updated: 2027-01-02T05:03:02Z
---

Found by the verifier of ACRED-143 at 85d9eff. In the terminal UI, ctrl+f and ctrl+b are bound to paging in the list of actions and in the picker, but the text being typed takes them first, so they move the cursor. pgdn and pgup page.

## Acceptance criteria

- [ ] No key is bound, or named in docs/tui.md, in a place where it does something else

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
