---
id: ACRED-22
title: Keep earlier prompt answers out of the password and TOTP prompts
status: todo
priority: high
milestone: m1
created: 2026-12-30T21:09:42Z
updated: 2026-12-30T21:43:18Z
---

Found while verifying ACRED-8 (239c9b7).

1. internal/cli/prompt.go leaves golang.org/x/term line history on. At the password prompt of `acred account add`, Up then Enter recalls the previous answer (the username, or "y") and saves it as the password with no sign that anything went wrong. The verifier reproduced it: the stored password was the username. Nothing leaks, but the account is wrong.
2. docs/design.md says a failure without --json prints its code and details. Usage errors and generic errors print only the message, and the generic "error" code is not in the documented list. Make the code and the document agree.

## Acceptance criteria

- [ ] Up and Down at the username, password, TOTP, and confirmation prompts never recall an earlier answer, and a test covers it
- [ ] docs/design.md matches what usage and generic failures print with and without --json

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
