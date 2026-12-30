---
id: ACRED-9
title: Implement acred mcp stdio server
status: todo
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
updated: 2026-12-30T19:34:32Z
---

Implement the `acred mcp` subcommand exposing acred's read and fill actions over MCP stdio using the official `github.com/modelcontextprotocol/go-sdk`.

### Design reference
See `docs/design.md` sections **Interface**, **Trust boundaries**, and **Implementation**.

### Requirements
- Command: `acred mcp [--user-data-dir <dir>]` (honoring `ACRED_USER_DATA_DIR`; leave clean seam for M2 `--cdp-endpoint` in ACRED-14 and `--allow-save*` flags in ACRED-16).
- Use `github.com/modelcontextprotocol/go-sdk` over stdio transport (`CGO_ENABLED=0`). Never write non-MCP logs or output to stdout.
- Register exactly three tools by default (do NOT register `save_account` unless `--allow-save` is added in ACRED-16):
  1. `list_accounts`:
     - Inputs: none.
     - Returns JSON list of accounts: `alias`, `origins`, `has_totp`, `created_via`.
  2. `fill_login`:
     - Inputs: `alias` (string, required), `target` (string, optional), `submit` (boolean, optional, defaults to `true`).
     - Returns structured JSON: `filled` (slice of field names), `submitted` (bool), `target` (string), `origin` (string).
  3. `fill_totp`:
     - Inputs: `alias` (string, required), `target` (string, optional), `submit` (boolean, optional, defaults to `true`).
     - Returns structured JSON: `filled`, `submitted`, `target`, `origin`.
- Error handling:
  - Return structured MCP tool error results (`IsError: true`) whose JSON payload contains `{"error":{"code":"<stable_code>","message":"...","details":{...}}}` so coding agents can programmatically recover from `ambiguous_tab`, `no_matching_tab`, `no_submit_control`, `totp_busy`, etc.
  - **Trust boundary**: never include passwords, TOTP seeds, or TOTP codes in tool responses, error messages, or stderr logs.

### Verification
- End-to-end MCP client/server unit tests using in-memory transport (`mcp.NewInMemoryTransports` or pipes) + `vault.MemoryStore` + fake `fill.Browser` verifying:
  - `tools/list` exposes exactly `list_accounts`, `fill_login`, and `fill_totp`.
  - `fill_login` and `fill_totp` default `submit` to `true` and honor `submit: false` and `target`.
  - Error responses preserve stable codes and recovery details without leaking secrets.
- Run `task race` and `task ci`.

## Acceptance criteria

- [ ] acred mcp serves MCP over stdio using github.com/modelcontextprotocol/go-sdk with CGO_ENABLED=0 and writes zero non-protocol bytes to stdout
- [ ] Default server registers exactly list_accounts, fill_login, and fill_totp (no save_account tool by default)
- [ ] fill_login and fill_totp default submit to true, honor submit=false and target, and return structured status with zero secrets
- [ ] Failures return structured MCP error payloads carrying stable acrederr codes and actionable recovery details
- [ ] In-memory MCP client/server tests pass under task race and task ci

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
