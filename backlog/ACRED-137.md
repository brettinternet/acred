---
id: ACRED-137
title: Fill a confirmation shown as text in German, French, and Spanish
status: todo
created: 2027-01-01T17:46:20Z
updated: 2027-01-01T17:46:20Z
---

A form that sets a password and shows its confirmation as type=text, as with a "Show password" switch, gets the new password in the other inputs, and the confirmation stays empty when its words are German, French, or Spanish. newInputs in internal/fill/page.js knows a repeated password by repeatsPassword, which has English words only. It also serves ordinary fills and registration.

ACRED-133 added the words of the four languages for the inputs of type password (says and kindWords in the same file). Found in its work.

## Acceptance criteria

- [ ] A confirmation of type text that says in German, French, or Spanish that it repeats the password is filled with the new password, or the form is refused before anything is saved
- [ ] An input of type text that does not say so gets no password

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
