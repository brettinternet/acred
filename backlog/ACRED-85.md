---
id: ACRED-85
title: Keep an account's commands from writing to the terminal
status: in-progress
type: bug
priority: medium
labels: [cli, security]
parent: ACRED-51
created: 2026-12-31T20:45:31Z
updated: 2026-12-31T20:45:44Z
---

A command of an account that opens `/dev/tty` itself can still write to the terminal during `acred account check` or `acred fill`.

### Intent
`acred account check` promises never to show what a command printed, and `docs/design.md` says that a command cannot prompt at the terminal. Its stdout and stderr are kept, but the terminal itself is not closed to it: `echo X >/dev/tty; echo ok` shows X. It does not reach acred's own output, errors, or `--json`.

### Found so far
- Seen by the verifier of ACRED-72 at a pseudo-terminal. `killGroup` in `internal/vault/command_unix.go` sets `Setpgid`, which keeps the controlling terminal. `Setsid` starts a session without one, and also makes a process group of its own, so that killing the group goes on working.
- Check that a manager that asks through a window or an agent, such as the 1Password application, still works, since it does not need the terminal.

## Acceptance criteria

- [ ] A command that writes to /dev/tty shows nothing on the terminal, in acred account check and in a fill, and one that reads from it does not wait
- [ ] A command that times out or is interrupted is still killed with its child processes

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
