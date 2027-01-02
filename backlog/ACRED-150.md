---
id: ACRED-150
title: Check the account again between reading a passkey and answering the page
status: draft
created: 2027-01-02T04:10:21Z
updated: 2027-01-02T04:10:21Z
---

Found by the verifier of ACRED-120 at c7723d2, with a hook in the store. A password fill checks the account again just before the first write. A sign-in with a passkey does not check between reading the key and answering the page, so an account denied there is still signed with. The name is withheld. The window is the time of signing, longer where a store reads the secret slowly.

## Acceptance criteria

- [ ] An account denied, removed, or renamed before the page is answered is not signed in with, as docs/design.md says of the first write

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
