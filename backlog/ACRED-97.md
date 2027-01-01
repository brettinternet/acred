---
id: ACRED-97
title: Clear the page when the native host is stopped during a fill
status: in-progress
type: bug
priority: medium
labels: [extension, security]
blocked_by: [ACRED-92]
created: 2026-12-31T23:12:19Z
updated: 2027-01-01T02:26:09Z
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

- [x] A native host that gets SIGTERM while a fill has written a secret and not ended clears it before it exits, and exits in bounded time
  Evidence: ran 236519a589bc: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium go test -race -tags browser -count=1 -v -run TestStoppedHost ./internal/e2e ./internal/extension 2>&1); status=$?; echo "$out"; [ $status -eq 0 ] && for s in popup agent hangup interrupted_twice page_never_answers agent_killed_after_the_signal agent_killed_before_the_signal agent_killed,_no_signal agent_stopped command_running; do echo "$out" | grep -q -- "--- PASS: TestStoppedHostClears/$s " || exit 1; done && echo "$out" | grep -q -- "--- PASS: TestStoppedHostAndGoneClientsAreCleared" && echo "$out" | grep -q -- "--- PASS: TestStoppedHostEndsInBoundedTime" && ! echo "$out" | grep -q -- "--- SKIP"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 236519a589bc: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 236519a589bc: sh -c 'base=$(git rev-parse acred-56-whole-website) && test -z "$(git diff --diff-filter=D --name-only $base HEAD)" && ! git diff $base HEAD -- "*_test.go" | grep -E "^-([^-]|$)|t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed e629bb3395b2: docs/design.md: Cleanup says when the native host clears for a client, what a close by the client leaves, the window before that close, a stopped client, the 10s limit, and a closed browser; the socket paragraph says realms of a gone connection are cleared first. Behaviours exercised by TestStoppedHostClears and the relay tests. No command help changed
