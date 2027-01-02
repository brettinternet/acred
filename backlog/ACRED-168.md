---
id: ACRED-168
title: Open the tabs of TestCodeAfterThePassword one at a time
status: draft
labels: [tooling]
created: 2027-01-02T10:18:45Z
updated: 2027-01-02T10:18:45Z
---

Seen on a Mac with 18 cores under load, in `go test -tags browser ./internal/fill`: eight subtests failed at once with `connection reset by peer` on `/json/new`. The subtests run in parallel, as many at once as there are cores, and each connects to the debugging port of one browser, which likely takes only a few waiting connections. CI has few cores and has not shown it.

Where: internal/fill/code_browser_test.go and `OpenTab` in internal/chrometest/chrome.go, which could open one tab at a time.

## Acceptance criteria

- [ ] The test passes 20 times in a row on a Mac with 18 cores under load

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
