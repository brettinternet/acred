---
id: ACRED-102
title: Sign one passkey request once, and read odd options as a browser does
status: in-progress
type: bug
priority: low
blocked_by: [ACRED-83]
created: 2027-01-01T00:47:15Z
updated: 2027-01-01T03:20:09Z
---

Two small faults in signing in with a passkey, from the first verification of ACRED-83 at cda9709. Neither signs for another origin or relying party.

### Found so far
- Two fills at once of an account that agents may use without asking (`allow`) sign the same request of the page twice (10 of 10 runs). One answer is delivered, and the other call says that the page did not take it. An account that asks first (`confirm`) does not do it.
- An `allowCredentials` of `5`, `{}`, or `null` is read as no list, an `rpId` of `null` or `""` as the host, and a `challenge` of `5` as five zero bytes, and all are signed. The verifier expected that the `get()` of a browser rejects most of these, and did not try it.

### Requirements
- One request is signed at most once, also by two acred processes at once.
- Try each odd option with the `get()` of Chromium first. Where it rejects, acred rejects with the same kind of error and signs nothing. Look at what registering does with its own options too.

## Acceptance criteria

- [ ] Two fills at once of one request give one signature, and the other call fails with an error that says what happened
- [ ] Options that the get() of Chromium rejects are rejected by acred without a signature

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
