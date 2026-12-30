---
id: ACRED-23
title: Check credential command output and stop commands when the terminal closes
status: todo
priority: medium
milestone: m2
created: 2026-12-30T21:19:27Z
updated: 2026-12-30T21:43:18Z
---

Found while verifying ACRED-15 (2d5933a).

1. Output of --totp-command is not checked. "12345", "not a code", and two lines all reach the page with no error. On split one-character boxes, page.js indexes the code per box, so a short code types "undefined" into the extra boxes and a long one is cut off.
2. cmd/acred handles only SIGINT and SIGTERM. Closing the terminal (SIGHUP) leaves a running command behind with no time limit.
3. Command stdout has no size limit; a 100 MB value was accepted.

## Acceptance criteria

- [ ] A TOTP command whose output is not exactly the expected number of digits returns source_failed without quoting the output, and a test covers it
- [ ] SIGHUP to acred kills a running credential command
- [ ] Command output over a small fixed limit returns source_failed

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
