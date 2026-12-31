---
id: ACRED-82
title: Add a passkey for acred to an account
status: draft
type: feature
priority: medium
labels: [cdp, security]
blocked_by: [ACRED-73]
created: 2026-12-31T19:42:38Z
updated: 2026-12-31T19:53:22Z
---

Let a person add to an account a passkey whose private key acred makes and keeps.

### Intent
The design is under Passkeys in `docs/design.md`, proposed and not implemented (ACRED-73). An account can hold a passkey only if acred made it, so this comes before signing in with one.

### Open, for the owner
acred would tell the site that a user was present, and verified where it requires that, when nobody is. WebAuthn allows neither claim without the act. Approve that, or require a person's confirmation for each use.

## Acceptance criteria

- [ ] A passkey is added to an account over CDP with the two calls of the design, and the test application accepts the registration
- [ ] The private key is made in acred, kept in the store's secret part, and is in no output, argument, log, tool response, or message to the browser
- [ ] The origin and the relying party ID are checked against the account before anything is saved or answered
- [ ] A replacement of a passkey is asked about, and no other save drops one without saying so
- [ ] The result names the algorithm and says when it is classical, and ML-DSA is chosen when the site offers it

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled

## Notes

From the verification of ACRED-73, to settle here or in ACRED-83: the design does not say that a secure context is required (an --allow-http site passes its checks); it does not name the command that registers, or the relying party ID when the request leaves it out; it does not say when the replacement of get() is removed if the page never calls it; and on an answer built in the page, the inherited toJSON() and getClientExtensionResults() throw TypeError, so acred has to define its own.
