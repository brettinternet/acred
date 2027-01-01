---
id: ACRED-118
title: Do not submit the current password alone on a change form split in two
status: todo
type: bug
priority: low
created: 2027-01-01T03:47:32Z
updated: 2027-01-01T04:00:10Z
---

A change-password page that has the current password in one form element and the new ones, marked `new-password`, in another looks like a sign-in beside a sign-up. A person's fill would then submit the form with the current password alone.

### Found so far
- By the worker of ACRED-87, from reading `internal/fill/page.js`, not run. Unmarked new ones in another form are refused with `ambiguous_field`.
- A sign-in beside a sign-up on one page is common and must go on working.

### Requirements
- Try it first, and look for real sites that split the form so. If it is only theory, close this with what was tried.
- Otherwise prefer a rule that fills without submitting over one that refuses.

## Acceptance criteria

- [ ] On a page with the current password in one form and two marked new ones in another, a fill by a person does not submit, and a sign-in beside a sign-up still does

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled

## Notes

Closed as theory, with no change of code.

Tried in a headless Chromium, for a fill by a person and by an agent: on a change form split in two, acred fills the current password, submits that form alone, and leaves the new inputs empty. A sign-in beside a sign-up is filled and submitted, as it should be.

No real site was found that splits the form. The change forms of Django admin, Devise, Laravel Breeze, Gitea, Mastodon, and WooCommerce each hold both in one. Pages behind a sign-in could not be read, so this does not prove that none does.

The marks do not tell a split form from a sign-in that asks for the password alone, beside a sign-up. What is left is whether either form has an input for a username, which is a guess, and would stop good sign-ins.

Open it again if a real site turns up, with its markup.
