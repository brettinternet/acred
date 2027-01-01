---
id: ACRED-124
title: Refuse many passkey requests of a page at once
status: in-progress
type: bug
priority: low
created: 2027-01-01T04:34:30Z
updated: 2027-01-01T05:04:56Z
---

A page that makes very many passkey requests at once keeps a call of acred busy far past the 5 seconds that a page is given.

### Found so far
- By the verifier of ACRED-84, by trying it: `hold` in `internal/fill/passkey.go` refuses the requests of a page one by one, each with a call of its own. With 20,000 of them a call took 5 seconds over CDP and 49 over the extension. Nothing is signed.

### Requirements
- Refuse them all in one operation of `passkey.js`, and have the page's script report no more than what acred needs to tell that there are several.

## Acceptance criteria

- [ ] A page with thousands of waiting passkey requests is refused within the time limit of one call, over CDP and the extension

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
