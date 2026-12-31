---
id: ACRED-90
title: Keep the terminal UI usable after a bad paste or a crash
status: todo
type: bug
priority: low
labels: [cli]
parent: ACRED-42
blocked_by: [ACRED-43]
created: 2026-12-31T21:15:11Z
updated: 2026-12-31T21:15:11Z
---

Seen by the verifier of ACRED-43, in a pseudo-terminal.

### Found so far
- A paste into the filter that holds an unterminated `ESC ]` makes the input parser swallow the keys that follow, `ctrl+c` included. SIGTERM still quits. This may be in Bubble Tea and not in acred: find out first, and if so report it there and say here what acred can do about it.
- A panic in a goroutine that Bubble Tea does not own, or a SIGQUIT, leaves the terminal raw and on the alternate screen. A panic in `Update` or in a command restores it.
- At 80x24, FIELDS goes entirely when one username is "from a command", and the lines of detail do not show the fields either, so they are nowhere to be seen. The order in `docs/tui.md` is followed; the detail could name them.
- Two tests prove less than they say: in `internal/cli/tui_test.go` the case for `--store` passes the value that the configuration already has, and the count of store reads in `internal/tui/tui_test.go` leaves out those of the checks.

## Acceptance criteria

- [ ] After a paste that holds an unterminated escape sequence, ctrl+c still quits
- [ ] At 80x24 the fields of the selected account can be seen whatever the usernames are
- [ ] The test for --store fails if the flag is ignored, and the count of store reads includes the checks

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
