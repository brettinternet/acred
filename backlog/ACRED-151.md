---
id: ACRED-151
title: Refuse passkey requests of a page that breaks Map or an abort signal
status: draft
created: 2027-01-02T04:10:21Z
updated: 2027-01-02T04:10:21Z
---

Found by the verifier of ACRED-124 at c7723d2, by running it. passkey.js uses the methods of the page: with a broken Map.prototype.keys none of 500 waiting requests is refused, a size that says 0 gets one of 500 signed, and a removeEventListener that throws stops the refusal partway, with one request that never settles.

## Acceptance criteria

- [ ] With Map and AbortSignal methods replaced by the page, several waiting requests are all refused and none is signed

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
