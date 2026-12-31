---
id: ACRED-85
title: Say that an account's commands can reach the terminal
status: done
type: bug
priority: low
labels: [cli, security]
parent: ACRED-51
created: 2026-12-31T20:45:31Z
updated: 2026-12-31T21:14:29Z
---

`docs/design.md` says that a command of an account cannot prompt at the terminal. It can, by opening `/dev/tty` itself.

### Decided
The owner decided this on 2026-12-31: commands keep the terminal, and the docs say so.

A session of its own for each command (`Setsid`) was built and works, in f0f21fb, which did not land. But the app integration of `op` remembers an approval by the terminal session (https://developer.1password.com/docs/cli/app-integration-security/). With a new session for each command, 1Password would ask for each value of each fill, within the 10 seconds a command has, and in the fills of agents too. Ansible had this, and going back to a process group ended it (https://forum.ansible.com/t/1password-broken-due-to-each-fork-calling-setsid-without-tty/45603). It was not tried here, since `op` is not installed.

What stays open is small: the person writes these commands, and what one writes to `/dev/tty` is in no output, error, or `--json` of acred, and in no tool response.

## Acceptance criteria

- [x] docs/design.md and the help say what a command can still do at the terminal, and nothing in them, README.md, or a comment says that it cannot
  Evidence: ran 08643edea29c: sh -c 'grep -q "one that opens .*/dev/tty.* itself can show something there, and a read from it gets nothing and stops the command until its time is over" docs/design.md && h="$(mise exec -- go run ./cmd/acred account check --help)" && printf '\''%s'\'' "$h" | tr '\''\n'\'' '\'' '\'' | grep -q "command that opens /dev/tty itself can still write to the terminal" && ! grep -rniE "cannot (prompt|write|reach|show|open)[^.]*(terminal|tty)|anything a command printed" README.md docs internal cmd'
- [x] A command runs as on main, in a process group of its own and not a session of its own, and a comment there says why
  Evidence: ran 08643edea29c: sh -c 'test "$(git diff --name-only main HEAD -- '\''*.go'\'' go.mod go.sum | tr '\''\n'\'' '\'' '\'')" = "internal/cli/account.go internal/vault/command_unix.go " && ! git diff -U0 main HEAD -- internal/vault/command_unix.go | grep -E '\''^[-+][^-+]'\'' | grep -vE '\''^\+[[:space:]]*//'\'' && grep -q "Not Setsid: op remembers" internal/vault/command_unix.go && grep -q "Setpgid: true" internal/vault/command_unix.go && o="$(mise exec -- go test -v ./cmd/acred ./internal/fill -run '\''^(TestHangup|TestCommandCancel|TestCommandOutputLimit)$'\'' -count=1)" && test "$(printf '\''%s\n'\'' "$o" | grep -cE '\''^--- PASS'\'')" = 3'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 08643edea29c: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 08643edea29c: sh -c 'git diff --quiet main HEAD -- '\''*_test.go'\'' Taskfile.yml .github'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 08643edea29c: sh -c 'grep -q "but it keeps the terminal" docs/design.md && mise exec -- go run ./cmd/acred account check --help | grep -q "can still write to the terminal" && test "$(git diff --name-only main HEAD | tr '\''\n'\'' '\'' '\'')" = "docs/design.md internal/cli/account.go internal/vault/command_unix.go " && mise exec -- task check:format'
