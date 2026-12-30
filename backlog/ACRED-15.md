---
id: ACRED-15
title: Support external credential manager commands via --*-command flags
status: done
type: feature
priority: medium
labels: [cli, keychain, security]
milestone: m2
blocked_by: [ACRED-8]
refs: [docs/design.md]
files: [internal/vault/, internal/fill/, internal/cli/]
created: 2026-12-30T19:34:02Z
updated: 2026-12-30T21:19:25Z
---

Allow `acred account add` to register shell commands for username, password, and/or TOTP so `acred` can retrieve secrets from external credential managers (e.g. Bitwarden, 1Password, pass) at fill time.

### Design reference
See `docs/design.md` sections **Accounts and secrets → Other credential managers**, **Interface**, and **Trust boundaries**.

### Requirements
- Extend `acred account add <alias> --origin <origin>... [--allow-http]` with:
  - `--username-command <cmd>`
  - `--password-command <cmd>`
  - `--totp-command <cmd>`
- Skip the interactive prompt for any field provided as a command; continue prompting (without echo for secrets) for remaining fields. Allow accounts that mix literal values and commands, or use commands for all fields.
- Store command strings as new optional keys in the secret part of the account's vault item alongside acred's origins (acred always enforces its own origins and never adopts a manager's URL matching).
- A TOTP command has no seed to describe it, so its metadata records 6 digits and a 30-second period.
- At fill time (ONLY after origin, field, and submit-control checks succeed):
  - Execute configured command(s) via the shell (`sh -c <cmd>`) inheriting acred's own environment (`os.Environ()`), honoring `ctx` cancellation and a 10-second timeout, which keeps a fill within a 60-second MCP request.
  - Run only the commands for the fields being filled: an identifier-first fill must not run the password command.
  - Give the command an empty stdin. Under `acred mcp`, stdin is the protocol stream.
  - Use stdout with trailing newline (`\r\n` / `\n`) trimmed.
  - For `--totp-command`: still reserve a slot in the `internal/totp` queue first, wait for the reserved step to begin, and then execute the command to fetch the current code.
- **Error handling & trust boundary**:
  - If a command exits non-zero, fails to start, times out, or produces empty output, return `*acrederr.Error` with code `source_failed` reporting the exit status alone — NEVER include stdout or stderr in error messages, details, or logs.
  - Commands are registered ONLY at the terminal via CLI. Nothing received over MCP may register or execute a command.

### Verification
- Unit tests covering literal+command mixed accounts, all-command accounts, trailing-newline trimming, exit-status-only `source_failed` (asserting secret text written to stdout/stderr is never leaked), TOTP queue ordering with `--totp-command`, and `has_totp=true` in `account list`.
- Run `task race` and `task ci`.

## Acceptance criteria

- [x] acred account add supports --username-command, --password-command, and --totp-command and skips interactive prompts only for fields supplied as commands
  Evidence: ran 2d5933a35731: sh -c 'mise exec go -- go test -count=1 ./internal/cli -run '\''TestCommandAccountCommands|TestAccountCommands|TestRefusedCommandLines'\'''
- [x] Configured commands run through the shell with acred's environment only after origin, field, and submit-control checks succeed
  Evidence: ran 2d5933a35731: sh -c 'mise exec go -- go test -count=1 ./internal/fill -run '\''TestCommandsFillOnlyTheirFields|TestRefusalsRunNoCommand|TestCommandCancel'\'''
- [x] TOTP commands still reserve and wait on the internal/totp queue before invoking the command
  Evidence: ran 2d5933a35731: sh -c 'mise exec go -- go test -count=1 ./internal/fill -run TestTOTPCommandWaitsItsTurn'
- [x] Failing or empty commands return acrederr source_failed reporting exit status alone with zero stdout/stderr leakage
  Evidence: ran 2d5933a35731: sh -c 'mise exec go -- go test -count=1 ./internal/fill -run TestCommandFailureReportsExitStatusAlone'
- [x] Commands cannot be registered or executed from any MCP input
  Evidence: ran 2d5933a35731: sh -c 'mise exec go -- go test -count=1 ./internal/vault -run TestCommandAccounts'
- [x] Unit tests pass under task race and task ci
  Evidence: ran 2d5933a35731: sh -c 'mise exec -- task race ci'
- [x] Only the commands for the fields being filled run, with an empty stdin
  Evidence: ran 2d5933a35731: sh -c 'mise exec go -- go test -count=1 ./internal/fill -run '\''TestCommandsFillOnlyTheirFields|TestRefusalsRunNoCommand|TestCommandStdinIsEmpty'\'''

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 2d5933a35731: sh -c 'mise exec -- task ci'
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 2d5933a35731: sh -c 'test -z "$(git diff --numstat main..HEAD -- '\''*_test.go'\'' | awk '\''$2 != 0'\'')"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 2d5933a35731: README status, account add help, and docs/design.md Other credential managers updated to the implemented contract
