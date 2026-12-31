---
id: ACRED-28
title: Test the compiled Linux program with a real keyring in CI
status: in-progress
type: test
priority: medium
labels: [tooling, keychain, mcp, cli]
milestone: m2
blocked_by: [ACRED-12, ACRED-16, ACRED-25]
files:
  - internal/e2e/
  - scripts/
  - .taskfiles/cli.yaml
  - .github/workflows/ci.yaml
  - docs/development.md
created: 2026-12-30T22:52:47Z
updated: 2026-12-31T03:34:10Z
---

Run the compiled `acred` with a real secret store on Linux, in CI.

### Intent
The end-to-end tests of ACRED-12 run the CLI and MCP server in process with an in-memory store. ACRED-13 checks the signed program by hand on macOS. Nothing exercises the compiled Linux program, its stdio server, or its store together.

### Requirements
- Build `bin/acred` with `task cli:build`, and run it as a subprocess under `dbus-run-session` with `gnome-keyring-daemon` and a throwaway keyring, as `scripts/test-linux-keyring.sh` does for the vault tests. Never touch the user's own keyring.
- Reuse the test application and the browser harness of `internal/e2e`. One browser tool is enough, since ACRED-12 covers both.
- Cover one path through each interface:
  - CLI: `account add` through a pseudo-terminal, `account list`, a two-step sign-in with `fill`, and `account rm`.
  - MCP: `acred mcp --allow-save` over real stdio, then `save_account`, `list_accounts`, and a two-step sign-in with `fill`.
- Check that no password, seed, or code appears in stdout or stderr, and that the server writes nothing but the protocol to stdout and exits when its stdin closes.
- Run it on the Linux job in `ci.yaml`, and add one task for it that also works from macOS through Docker.

### Out of scope
KWallet, macOS (ACRED-13), and release archives (ACRED-17).

## Acceptance criteria

- [x] The compiled program adds, lists, fills, and removes an account through the CLI with a throwaway gnome-keyring
  Evidence: ran 96c46ce1c651: mise exec task -- task test:compiled
- [x] The compiled acred mcp saves an account and completes a two-step sign-in over real stdio
  Evidence: ran 96c46ce1c651: mise exec task -- task test:compiled
- [x] Output of both contains no password, seed, or code, and the server's stdout carries only the protocol
  Evidence: ran 96c46ce1c651: mise exec task -- task test:compiled
- [x] The test runs in the Linux CI job and through one documented task
  Evidence: ran 96c46ce1c651: sh -c 'grep -q "task test:compiled" .github/workflows/ci.yaml && grep -q "task test:compiled" docs/development.md && mise exec task -- task test:compiled'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 96c46ce1c651: env MISE_TRUSTED_CONFIG_PATHS=/tmp/acred28-ci mise exec task -- task -d /tmp/acred28-ci ci # Run in a single-branch clone of HEAD in /tmp: in the shared repository betterleaks git also scans ACRED-34 branch commit 18299d2 (extension public key)
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 96c46ce1c651: git diff --exit-code --diff-filter=DM main...HEAD -- '*_test.go'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 96c46ce1c651: mise exec task -- task check:format # Read the diff: docs/development.md documents task test:compiled and that no fill runs at a terminal in it; docs/design.md Verification records what it checks; no command help changed
