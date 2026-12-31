---
id: ACRED-87
title: Fill the current password on a change form with unmarked new ones
status: todo
type: feature
priority: low
labels: [extension]
parent: ACRED-51
blocked_by: [ACRED-68]
created: 2026-12-31T20:45:31Z
updated: 2026-12-31T20:45:31Z
---

When a person fills a form that changes a password, and only the current one is marked, nothing is filled.

### Found so far
- Seen by both verifiers of ACRED-68: an input marked `current-password`, followed by two password inputs without a mark, is refused with `ambiguous_field`. The marked one is certain, so a person's fill can take it and leave the others empty, as ACRED-68 does when all are marked.
- An agent's fill stays as it is.

## Acceptance criteria

- [ ] From the popup, a form with one input marked current-password and two unmarked password inputs gets the current password only, and nothing is submitted
- [ ] acred fill and the MCP server refuse that form as before

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
