---
id: ACRED-148
title: Warn an agent of a sent code also where the account is withheld
status: draft
created: 2027-01-02T04:10:21Z
updated: 2027-01-02T04:10:21Z
---

Found by the verifier of ACRED-121 at c7723d2, by running it. In a sign-in over several pages, the wait after the last code can fail (lost connection, error page) while the name of the account is withheld. The agent is then told "nothing was filled or submitted" of the next page, and not what a caller that named the account is told: that what was submitted may have arrived, and to look at the page before another try, which could lock the account. Code: withheld in internal/fill/fill.go, end in internal/fill/follow.go.

## Acceptance criteria

- [ ] An agent that named no account gets the same warning about what was submitted as one that named it, without the name

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
