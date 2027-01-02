---
id: ACRED-155
title: Check 1Password against a real account
status: draft
type: chore
priority: low
labels: [human]
created: 2027-01-02T04:12:18Z
updated: 2027-01-02T04:12:18Z
---

Nobody has an account to check with, so this is a draft. From ACRED-63, ACRED-70, ACRED-72, and ACRED-76. `op read` and `op item get` of the real `op` were checked against a stand-in Connect server (`docs/design.md`, Verified). What is left needs an account, since `op` refuses it with Connect.

## Acceptance criteria

- [ ] Human: pick an item with a TOTP secret in acred tui, and sign in with it
- [ ] Human: run acred account check on that account with 1Password unlocked and locked, and record the results under Verified in docs/design.md
- [ ] Human: import a 1PUX export with acred import, sign in with an account that has a TOTP secret, then delete the file
- [ ] Human: with a service account whose token is only in acred's store, have an agent sign in with an account that names it

## Definition of done

