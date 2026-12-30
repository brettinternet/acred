---
id: ACRED-9
title: Implement acred mcp stdio server
status: done
type: feature
priority: high
labels: [mcp, cli, security]
milestone: m1
blocked_by: [ACRED-8]
refs: [docs/design.md]
files:
  - internal/cli/mcp.go
  - internal/cli/mcp_test.go
  - internal/cli/root.go
  - go.mod
  - go.sum
created: 2026-12-30T19:32:56Z
updated: 2026-12-30T21:49:15Z
---

Implement the `acred mcp` subcommand exposing acred's read and fill actions over MCP stdio using the official `github.com/modelcontextprotocol/go-sdk`.

### Design reference
See `docs/design.md` sections **Interface**, **Trust boundaries**, and **Implementation**.

### Requirements
- Command: `acred mcp [--user-data-dir <dir>]` (honoring `ACRED_USER_DATA_DIR`).
- The server usually starts before the browser, and outlives browser restarts. Resolve the profile directory at startup, but open the store and connect to the browser on each tool call. Neither being unavailable may stop the server from starting.
- With the default profile directory, write `.acred/.gitignore` at startup, so the profile is ignored before the first fill.
- Use `github.com/modelcontextprotocol/go-sdk` over stdio transport (`CGO_ENABLED=0`). Never write non-MCP logs or output to stdout.
- Register exactly three tools by default (do NOT register `save_account` unless `--allow-save` is added in ACRED-16):
  1. `list_accounts`:
     - Inputs: `url` (string, optional): return only the accounts that may be filled on that page, so the agent does not interpret origin patterns itself.
     - Returns JSON list of accounts: `alias`, `origins`, `has_totp`, `created_via`.
  2. `fill_login`:
     - Inputs: `alias` (string, required), `target` (string, optional), `submit` (boolean, optional, defaults to `true`).
     - Returns structured JSON: `filled` (slice of field names), `submitted` (bool), `target` (string), `origin` (string).
  3. `fill_totp`:
     - Inputs: `alias` (string, required), `target` (string, optional), `submit` (boolean, optional, defaults to `true`).
     - Returns structured JSON: `filled`, `submitted`, `target`, `origin`.
- Error handling:
  - Return structured MCP tool error results (`IsError: true`) whose JSON payload contains `{"error":{"code":"<stable_code>","message":"...","details":{...}}}` so coding agents can programmatically recover from `ambiguous_tab`, `no_matching_tab`, `no_submit_control`, `totp_busy`, etc.
  - Report an error without a stable code as `error`, as the CLI does.
  - **Trust boundary**: never include passwords, TOTP seeds, or TOTP codes in tool responses, error messages, or stderr logs.

### Verification
- End-to-end MCP client/server unit tests using in-memory transport (`mcp.NewInMemoryTransports` or pipes) + `vault.MemoryStore` + fake `fill.Browser` verifying:
  - `tools/list` exposes exactly `list_accounts`, `fill_login`, and `fill_totp`.
  - `fill_login` and `fill_totp` default `submit` to `true` and honor `submit: false` and `target`.
  - Error responses preserve stable codes and recovery details without leaking secrets.
- Run `task race` and `task ci`.

## Acceptance criteria

- [x] acred mcp serves MCP over stdio using github.com/modelcontextprotocol/go-sdk with CGO_ENABLED=0 and writes zero non-protocol bytes to stdout
  Evidence: ran abc7f262bd6b: task smoke
- [x] Default server registers exactly list_accounts, fill_login, and fill_totp (no save_account tool by default)
  Evidence: ran abc7f262bd6b: mise exec -- go test -count=1 -v -run '^TestMCPTools$' ./internal/cli
- [x] fill_login and fill_totp default submit to true, honor submit=false and target, and return structured status with zero secrets
  Evidence: ran abc7f262bd6b: mise exec -- go test -count=1 -v -run '^TestMCPTools$' ./internal/cli
- [x] Failures return structured MCP error payloads carrying stable acrederr codes and actionable recovery details
  Evidence: ran abc7f262bd6b: mise exec -- go test -count=1 -v -run '^TestMCPErrors$' ./internal/cli
- [x] In-memory MCP client/server tests pass under task race and task ci
  Evidence: ran abc7f262bd6b: task ci
- [x] The server starts with no browser running and an unavailable store, reports each as a tool error, and fills after a browser starts or restarts
  Evidence: ran abc7f262bd6b: mise exec -- go test -count=1 -v -run '^TestMCPStartsWithoutStoreOrBrowser$' ./internal/cli
- [x] list_accounts with a url returns only the accounts whose origins match it, and never reads a secret
  Evidence: ran abc7f262bd6b: mise exec -- go test -count=1 -v -run '^TestMCPListAccounts$' ./internal/cli

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran abc7f262bd6b: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed c08cce18e2b3: git diff main..0f8f1ad: no test deleted or skipped. Contract change (user decision): tab titles removed from candidates and fill.Page, so title fields were dropped from expected values in cdp_test, fill_test, and commands_test (human candidate line); TestLargeMessage now makes its 100 KiB message from the URL instead of the title; the redaction case added by this task asserts URLs instead of titles [Confirmed by the independent verifier at 0f8f1ad; landed unchanged apart from a rebase as abc7f262bd6b91e96504eb230d14aba363969bd1.]
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed c08cce18e2b3: README status covers account, fill, mcp, and credential commands; mcp --help matches; docs/design.md states MCP fill results name the tab target (CLI keeps target_id), candidates are target ID and redacted URL, non-http URLs give the scheme only, and why titles are left out [Confirmed by the independent verifier at 0f8f1ad; landed unchanged apart from a rebase as abc7f262bd6b91e96504eb230d14aba363969bd1.]
