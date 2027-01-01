---
id: ACRED-119
title: Ask the browser for its version once in a test run
status: in-progress
type: bug
priority: medium
created: 2027-01-01T04:03:51Z
updated: 2027-01-01T04:03:51Z
---

A browser test sometimes fails before it begins, with `signal: killed` and no more. `SkipWithoutExtensions` in `internal/chrometest/extension.go` runs the browser with `--version` for every test, and something kills that process.

### Found so far
- Twice on 2026-12-31, on a Mac with many browsers running: `TestStoppedHostClears/hangup` (`stop_test.go:97`) and `TestFillRefusesWhereAcredCannotAsk` (`approve_test.go:184`), both after 0.00s, and both in a process whose test before had just ended. Run again, they pass.
- What kills it is not known. The command alone ran 300 times without a failure, no crash report was written, and no agent was seen to kill browsers.

### Requirements
- Ask for the version once in a test process, since it does not change.
- An error says which command failed, so that the next one can be told from a failure of acred.
- Do not try again on a failure of the browser itself or of a test.

## Acceptance criteria

- [ ] The browser tests run the browser with --version at most once in a process, and a failure of that command names it

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
