---
id: ACRED-133
title: Change a password in forms that mark no input
status: in-progress
type: feature
priority: medium
labels: [extension, security]
parent: ACRED-51
blocked_by: [ACRED-59]
created: 2027-01-01T12:41:33Z
updated: 2027-01-01T16:48:50Z
---

"Change password" in the popup refuses many real forms that a person finds plain, because the site marks no input with `autocomplete`.

### Intent
ACRED-59 fills the current and the new password only where the site's marks, or a few English words, say which input is which. It refuses the rest before anything is saved, which is safe. Its check tried about 85 forms and found these refused:
- current, new, and confirm without marks, in the styles of Microsoft, Amazon, and Laravel, also with the current one last
- current and new without marks and without a confirmation
- the same in German, French, and Spanish, and sign-ups without marks in German and Spanish
- all three marked `off`
- an unmarked sign-in beside an unmarked sign-up, and an unmarked change of e-mail beside a change of password
- a PIN or a hint between the inputs
- inputs that are read-only until they are focused, and hidden honeypot inputs
- a current password that is marked and shown as text

These saved the account and filled nothing: a reset page that shows the new password as text, as WordPress has it, and a sign-up marked `current-password`.

### To settle
- Whether the words of an input's own label, name, and placeholder are enough where each of the inputs says plainly what it is, and no other reading is possible. ACRED-59 was told to refuse three unmarked inputs, so the owner's rule changes here.
- Which languages, and how a word list is kept small.

### Requirements
- A wrong value in an input is worse than a refusal: the old password in an input for a new one, or in a PIN or a security answer, never.
- One table of forms in `internal/fill`, which ACRED-59 starts, says for each what goes where.

## Acceptance criteria

- [ ] A change form whose inputs say in words which is the current, the new, and the confirmation is filled without marks
- [ ] An input whose words do not say what it is gets no password, and the form is refused before anything is saved
- [ ] docs/design.md says which words and languages count

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled

## Notes

### Decided by the owner (2027-01-01)
- A form without marks is filled where every one of its password inputs says by its own label, name, or placeholder, as a whole phrase, which it is: the current, the new, or the confirmation. One unclear input refuses the form, and nothing is saved.
- The rule for a whole phrase is the one that ACRED-59 ends with for the current password. Languages: English, German, French, and Spanish.

### Plain forms that ACRED-59's rule refuses, found by its last check
- "Votre mot de passe actuel", and "Ihr" and "Su": the formal words for "your".
- A placeholder of dots beside a true label, a "Show" button or an icon's title inside the label.
- "Neues Passwort bestätigen", and other confirmations whose verb comes last.

### To close with it
- An input whose `title`, or whose name such as `pin`, disagrees with a label "Current password" still gets the old password. Two inputs marked `new-password`, "New password" and "Verify your identity", both get the new one.
- An unfilled password that was then filled by choosing the account is not forgotten, so the next "Change password" fills it again instead of making one.
- After a lost connection to the host, the message does not say that the site may have the new password, though docs/design.md says so for any failure that leaves it unknown.
