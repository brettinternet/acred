---
id: ACRED-84
title: Use passkeys through the extension
status: in-progress
type: feature
priority: low
labels: [security]
blocked_by: [ACRED-83]
created: 2026-12-31T19:42:41Z
updated: 2027-01-01T03:19:47Z
---

Add and use an account's passkey in a browser reached through the extension.

### Intent
The design is under Passkeys in `docs/design.md`, proposed and not implemented (ACRED-73). A MAIN world script, shipped as a file, does it with no new permission.

## Acceptance criteria

- [ ] A passkey is added and signs in to the test application through the extension transport, with no new permission in the manifest
- [ ] The refusals of the CDP transport hold, and the extension answers only in the document that was checked

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
