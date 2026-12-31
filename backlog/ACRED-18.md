---
id: ACRED-18
title: Update README, CLI help, and documentation for implemented interface
status: in-progress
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
updated: 2026-12-31T04:37:14Z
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

- [ ] README.md documents implemented account, fill, and mcp commands, Chrome DevTools MCP / Playwright MCP setup snippets, and platform keychain behavior
- [ ] CLI --help text across all subcommands accurately matches implemented flags and environment variables with no stub or unimplemented claims
- [ ] docs/design.md matches all settled implementation contracts
- [ ] task check:format and task ci pass

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
