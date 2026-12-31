---
id: ACRED-37
title: Do not report a sign-in as submitted when the page only replaced its inputs
status: draft
created: 2026-12-31T03:34:40Z
updated: 2026-12-31T03:34:40Z
---

In internal/fill/page.js, left() counts inputs that are gone as taken by the page. When signing in, a page that replaces its password input as it is filled, for example with a filled copy shown as text, therefore gets success with submitted true, though nothing was submitted and the password is still in the page. Found while verifying ACRED-26, which fixes this for new passwords only. Reproduce with an input listener on the password input: var n=t.cloneNode(); n.type="text"; n.value=t.value; t.replaceWith(n). Any fix must keep single-page sign-ins that remove or empty the form working.

## Acceptance criteria

- [ ] A sign-in on a page that replaces the filled password input before any submit is not reported as submitted, and leaves no password in the page
- [ ] Pages that sign in by script and remove or empty the form still succeed

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
