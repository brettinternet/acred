---
id: ACRED-23
title: Check credential command output and stop commands when the terminal closes
status: done
priority: medium
milestone: m2
created: 2026-12-30T21:19:27Z
updated: 2026-12-30T22:53:18Z
---

Found while verifying ACRED-15 (2d5933a).

1. Output of --totp-command is not checked. "12345", "not a code", and two lines all reach the page with no error. On split one-character boxes, page.js indexes the code per box, so a short code types "undefined" into the extra boxes and a long one is cut off.
2. cmd/acred handles only SIGINT and SIGTERM. Closing the terminal (SIGHUP) leaves a running command behind with no time limit.
3. Command stdout has no size limit; a 100 MB value was accepted.

## Acceptance criteria

- [x] A TOTP command whose output is not exactly the expected number of digits returns source_failed without quoting the output, and a test covers it
  Evidence: ran 83eecc0db0de: mise exec -- task test PKG=./internal/fill -- -count=1 -v -run TestTOTPCommandOutputMustBeACode
- [x] SIGHUP to acred kills a running credential command
  Evidence: ran 83eecc0db0de: mise exec -- task test PKG=./cmd/acred -- -count=1 -v -run TestHangup # verifier
- [x] Command output over a small fixed limit returns source_failed
  Evidence: ran 83eecc0db0de: mise exec -- task test PKG=./internal/fill -- -count=1 -v -run TestCommandOutputLimit # verifier

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 83eecc0db0de: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 83eecc0db0de: sh -c '! git diff main...HEAD -- "*_test.go" | grep -q "^-[^-]"' # verifier
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed ccfa075cf3fc: docs/design.md states the implemented output limit, TOTP digit rule, and signal handling; command help (--totp-command, 6-digit) and README needed no change. [Confirmed by the independent verifier at 2b9a3ef; landed as 83eecc0db0dea10940fddfbe7f108872f6cab76b, unchanged apart from a rebase.]
