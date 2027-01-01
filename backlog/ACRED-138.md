---
id: ACRED-138
title: Keep a code that looks like a time in the browser log from failing a test
status: todo
priority: low
created: 2027-01-01T19:28:13Z
updated: 2027-01-01T19:28:13Z
---

TestExtensionWithoutCDP failed once in a run of task test:browser with "text holds a secret", and passed 3 of 3 alone with no change. The text it showed was only what Chromium writes about its display link, with lines such as [95685:506914187:0101/101313.757508:ERROR:...].

Likely cause, not confirmed: noSecrets (internal/e2e/secrets_test.go) looks for the six digits of a code anywhere in the text, and the process numbers and times in those lines are long runs of digits that can hold them. Found in the work on ACRED-133.

## Acceptance criteria

- [ ] The cause is shown, by a log line that holds the digits of a code
- [ ] Such a line fails no test, and a code that the browser or host does write still does

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
