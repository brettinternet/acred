---
id: ACRED-22
title: Keep earlier prompt answers out of the password and TOTP prompts
status: in-progress
priority: high
milestone: m1
created: 2026-12-30T21:09:42Z
updated: 2026-12-30T22:36:00Z
---

Found while verifying ACRED-8 (239c9b7).

1. internal/cli/prompt.go leaves golang.org/x/term line history on. At the password prompt of `acred account add`, Up then Enter recalls the previous answer (the username, or "y") and saves it as the password with no sign that anything went wrong. The verifier reproduced it: the stored password was the username. Nothing leaks, but the account is wrong.
2. docs/design.md says a failure without --json prints its code and details. Usage errors and generic errors print only the message, and the generic "error" code is not in the documented list. Make the code and the document agree.

## Acceptance criteria

- [x] Up and Down at the username, password, TOTP, and confirmation prompts never recall an earlier answer, and a test covers it
  Evidence: ran 6afb69767cdc: mise exec -- go test ./internal/cli -run TestPromptsRecallNoEarlierAnswer -count=1 # verifier run
- [x] docs/design.md matches what usage and generic failures print with and without --json
  Evidence: ran 6afb69767cdc: mise exec -- go test ./internal/cli -run 'TestRefusedCommandLines|TestUsageErrorsReturnExit2|TestReportAcredError' -count=1 # verifier run

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 6afb69767cdc: mise exec -- task ci # verifier run
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 6afb69767cdc: sh -c '! git diff main...HEAD -- "*_test.go" | rg -q -e "^-([^-]|$)" -e "^[+].*Skip"' # verifier run
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 6afb69767cdc: mise exec -- task check:format # Reviewed branch diff: docs/design.md failure paragraph matches root.go behavior; no help or README change needed.
