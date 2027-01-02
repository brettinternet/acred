---
id: ACRED-162
title: Reword what the window of the popup is given in ACRED-81
status: draft
created: 2027-01-02T08:00:53Z
updated: 2027-01-02T08:00:53Z
---

The second criterion of ACRED-81 says that the window is given the site and the name only, and nothing that was typed. Since ACRED-61 the window of a new account is also given the address of the sign-in page of the tab, without query and fragment, and the origin of the tab, so that the page to open is kept. Neither is typed or secret, and the documents say so since 6eadf4a. Recommended: reword the criterion to match. Otherwise the window has to ask the host for the page.

## Acceptance criteria

- [ ] The owner has chosen, and the second criterion of ACRED-81 and the behavior agree

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
