---
id: ACRED-149
title: Do not say submitted false where the site may have the new password or passkey
status: draft
created: 2027-01-02T04:10:21Z
updated: 2027-01-02T04:10:21Z
---

Found by the verifier of ACRED-130 at c7723d2, with a fake browser. In SetPassword (internal/fill/set.go) maybeSent removes details.submitted, and leaves puts submitted:false back beside "the site may have the new password". A passkey registration whose answer is lost likewise ends with submitted:false and "nothing secret was put in the page".

## Acceptance criteria

- [ ] A failure that says the site may have a new password or passkey has no details.submitted, and says nothing that contradicts it

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
