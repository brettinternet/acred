---
id: ACRED-135
title: Record the picture of viewing and editing accounts again
status: in-progress
created: 2027-01-01T17:20:11Z
updated: 2027-01-01T17:20:18Z
---

docs/extension-accounts.png, shown in docs/extension-accounts.md, is out of date: "Open in window" is words and not an icon, Sites is one text box with no choice between the exact host and the whole website, and "Generate", "Change password", and the agents choice are missing. No script records it.

`task docs:popup` (internal/e2e/pictures_test.go, from ACRED-89) records the other two pictures of the popup from the real extension. Record this one in the same run, with made-up accounts and sites.

## Acceptance criteria

- [ ] `task docs:popup` records docs/extension-accounts.png too, and a second run leaves no difference in docs/
- [ ] The picture shows the popup as it is now in the states docs/extension-accounts.md describes: an account, a shown value, waiting for approval, editing, adding, and dark

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
