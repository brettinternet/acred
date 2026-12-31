---
id: ACRED-37
title: Do not report a sign-in as submitted when the page only replaced its inputs
status: done
created: 2026-12-31T03:34:40Z
updated: 2026-12-31T15:35:03Z
---

In internal/fill/page.js, left() counts inputs that are gone as taken by the page. When signing in, a page that replaces its password input as it is filled, for example with a filled copy shown as text, therefore gets success with submitted true, though nothing was submitted and the password is still in the page. Found while verifying ACRED-26, which fixes this for new passwords only. Reproduce with an input listener on the password input: var n=t.cloneNode(); n.type="text"; n.value=t.value; t.replaceWith(n). Any fix must keep single-page sign-ins that remove or empty the form working.

## Acceptance criteria

- [x] A sign-in on a page that replaces the filled password input before any submit is not reported as submitted, and leaves no password in the page
  Evidence: ran 95510bafa354: mise exec go bun -- go test -tags browser -count=1 ./internal/fill/ # signin-replaced-* refuse and leave no password; input-signin-* and script-signin succeed
- [x] Pages that sign in by script and remove or empty the form still succeed
  Evidence: ran 95510bafa354: mise exec go bun -- go test -tags browser -count=1 ./internal/fill/ # signin-replaced-* refuse and leave no password; input-signin-* and script-signin succeed

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 95510bafa354: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed 95510bafa354: only added cases to browser_test.go (52 lines added, none removed)
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 95510bafa354: design.md, Fill and submit, states the rule and what is not caught
