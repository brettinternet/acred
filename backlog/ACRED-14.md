---
id: ACRED-14
title: Add --cdp-endpoint and ACRED_CDP_ENDPOINT browser binding option
status: todo
type: feature
priority: medium
labels: [cdp, cli, mcp, security]
milestone: m2
blocked_by: [ACRED-7, ACRED-8, ACRED-9]
refs: [docs/design.md]
files: [internal/cdp/, internal/cli/]
created: 2026-12-30T19:34:02Z
updated: 2026-12-30T19:34:02Z
---

Add the `--cdp-endpoint` flag and `ACRED_CDP_ENDPOINT` environment variable as the highest-precedence browser binding option in `internal/cdp` and `internal/cli`.

### Design reference
See `docs/design.md` sections **Browser binding**, **Workspaces and shared sessions**, **Interface**, and **Trust boundaries**.

### Requirements
- Complete the 3-tier browser binding precedence in `internal/cdp` (never scanning ports, never falling back):
  1. `--cdp-endpoint` or `ACRED_CDP_ENDPOINT`: a loopback endpoint such as `http://127.0.0.1:9222`, `http://localhost:9222`, `http://[::1]:9222`, or direct loopback `ws://...` WebSocket debugger URL.
  2. `--user-data-dir` or `ACRED_USER_DATA_DIR`.
  3. Default `.acred/profile` under working directory.
- **Security boundary**: validate that the configured endpoint host is strictly loopback (`localhost`, `127.0.0.0/8`, `[::1]`). Reject non-loopback hosts cleanly before making any network connection.
- For `http://` endpoints, query `<endpoint>/json/version` (with short timeout and `ctx`) to read `webSocketDebuggerUrl`, verify the returned WebSocket URL is also loopback, and connect.
- Map unreachable/invalid endpoints to `browser_unavailable` (or usage error for malformed flag syntax).
- Wire `--cdp-endpoint` (env `ACRED_CDP_ENDPOINT`) onto `acred fill login`, `acred fill totp`, and `acred mcp`.

### Verification
- Unit tests with `httptest.NewServer` covering precedence (`endpoint > user-data-dir > default`), HTTP `/json/version` discovery, direct `ws://` loopback dialing, non-loopback rejection (both initial URL and spoofed `webSocketDebuggerUrl`), and unreachable endpoint → `browser_unavailable`.
- Run `task race` and `task ci`.

## Acceptance criteria

- [ ] Browser binding precedence resolves --cdp-endpoint / ACRED_CDP_ENDPOINT first, then --user-data-dir / ACRED_USER_DATA_DIR, then .acred/profile without fallback
- [ ] HTTP loopback endpoints discover webSocketDebuggerUrl via /json/version and direct ws:// loopback endpoints dial directly
- [ ] Non-loopback endpoint hosts (both supplied URL and returned webSocketDebuggerUrl) are rejected without connecting off-machine
- [ ] acred fill login, acred fill totp, and acred mcp all accept --cdp-endpoint and ACRED_CDP_ENDPOINT
- [ ] Unit tests pass under task race and task ci

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
