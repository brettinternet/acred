---
id: ACRED-97
title: Clear the page when the native host is stopped during a fill
status: todo
type: bug
priority: medium
labels: [extension, security]
blocked_by: [ACRED-92]
created: 2026-12-31T23:12:19Z
updated: 2026-12-31T23:12:19Z
---

A native host that a signal stops may leave the password of a running fill in the page.

### Found so far
- From the worker of ACRED-92, by reading and not run: `Serve` in `internal/extension/host.go` cancels the running fill of a person and then closes its connections at once, so the clearing that `Filler.Fill` sends has no way to the browser.
- The terminal UI waits for it: `awaitFills` in `internal/tui/fill.go`.
- When the browser itself closes the connection there is nobody to send it to. That case stays as it is.

### Requirements
- Try it first, with a page whose input handler blocks, as `internal/fill/interrupted_test.go` has it. If it does not happen, say so and close this.
- The wait is bounded, so that a host always ends.

## Acceptance criteria

- [ ] A native host that gets SIGTERM while a fill has written a secret and not ended clears it before it exits, and exits in bounded time

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
