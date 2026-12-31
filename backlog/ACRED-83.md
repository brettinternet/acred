---
id: ACRED-83
title: Sign in with an account's passkey
status: draft
type: feature
priority: medium
labels: [cdp, security]
blocked_by: [ACRED-82]
created: 2026-12-31T19:42:41Z
updated: 2026-12-31T19:42:41Z
---

Answer a site's request for a passkey on the account's sites, with a signature made outside the browser.

### Intent
The design is under Passkeys in `docs/design.md`, proposed and not implemented (ACRED-73).

## Acceptance criteria

- [ ] acred fill --only passkey, and the same over MCP, signs in to the test application with the two calls of the design, and the application verifies the signature
- [ ] A request from an origin the account does not allow, for another relying party ID, or in a document that replaced the one checked, is not signed
- [ ] No operation returns the private key, and it is never sent to the browser
- [ ] The browser's get() is back once the request is answered, aborted, or timed out

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
