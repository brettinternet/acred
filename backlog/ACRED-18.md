---
id: ACRED-18
title: Update README, CLI help, and documentation for implemented interface
status: done
type: docs
priority: medium
labels: [docs, cli, mcp]
milestone: m2
blocked_by:
  - ACRED-14
  - ACRED-15
  - ACRED-16
  - ACRED-5
  - ACRED-20
  - ACRED-25
  - ACRED-26
  - ACRED-27
  - ACRED-29
refs: [docs/design.md, README.md, docs/development.md]
files: [README.md, docs/development.md, docs/design.md, internal/cli/]
created: 2026-12-30T19:34:02Z
updated: 2026-12-31T04:46:06Z
---

Update `README.md`, `docs/development.md`, `docs/design.md`, and CLI `--help` text so all user-facing docs accurately describe the implemented CLI and MCP interface.

### Design reference
See `AGENTS.md` (distinguish implemented behavior from proposed behavior) and `docs/design.md` sections **Browser binding**, **Interface**, and **Platforms**.

### Requirements
- Update `README.md` with clear, concise usage instructions for implemented behavior only:
  - Registering accounts (`acred account add`, `list`, `rm`, `--field` and `--secret-field` named fields, built-in store and `--*-command` external credential managers).
  - Filling credentials and TOTP via CLI (`acred fill [alias]`, `--only`, `--target`, `--submit`, `--no-submit`, `--user-data-dir`, `--cdp-endpoint`).
  - Forms other than sign-in: filling by field name, and registering a user with a generated password.
  - Checked-in MCP client configurations for Chrome DevTools MCP and Playwright MCP plus `acred mcp` and `--allow-save` / `--allow-save-alias` / `--allow-overwrite` policy examples.
  - Platform keychain notes (macOS signed bundle / Data Protection keychain, Linux Secret Service).
- Audit all `acred ... --help` output in `internal/cli` to ensure every flag, env var, and subcommand description matches actual implementation.
- Reconcile `docs/design.md` with any contract details finalized during M1/M2 implementation.

### Verification
- Run `task check:format` and `task ci`.

## Acceptance criteria

- [x] README.md documents implemented account, fill, and mcp commands, Chrome DevTools MCP / Playwright MCP setup snippets, and platform keychain behavior
  Evidence: ran bdca287a27da: sh -c 'for w in "acred account add" "acred account list" "acred account rm" "acred fill" "\"args\": [\"mcp\"]" chrome-devtools-mcp @playwright/mcp "Data Protection keychain" "Secret Service"; do grep -qF -- "$w" README.md || { echo "missing $w"; exit 1; }; done'
- [x] CLI --help text across all subcommands accurately matches implemented flags and environment variables with no stub or unimplemented claims
  Evidence: claimed 7ea02e4ca458: Every acred --help and the MCP tools/list schema compared with the code; examples run with a temporary HOME and the file store against headless Chromium; fixes in cb01f1f [Confirmed by the independent verifier at 5aa578d; landed as bdca287a27da8fe91303c69af54a0735c9fb0b3d, rebased onto main; documentation only, read in full by the supervisor.]
- [x] docs/design.md matches all settled implementation contracts
  Evidence: claimed 7ea02e4ca458: Implemented-behavior statements compared with the code; fixes in 5aa578d. Exception left for ACRED-35's sections and one bullet it edits: see handoff [Confirmed by the independent verifier at 5aa578d; landed as bdca287a27da8fe91303c69af54a0735c9fb0b3d, rebased onto main; documentation only, read in full by the supervisor.]
- [x] task check:format and task ci pass
  Evidence: ran bdca287a27da: sh -c 'mise exec -- task check:format && mise exec -- task ci'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran bdca287a27da: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran bdca287a27da: git diff --exit-code main -- '*_test.go'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 7ea02e4ca458: Unimplemented behavior stays only under the Planned sections and Deferred; README and help audited against the code [Confirmed by the independent verifier at 5aa578d; landed as bdca287a27da8fe91303c69af54a0735c9fb0b3d, rebased onto main; documentation only, read in full by the supervisor.]
