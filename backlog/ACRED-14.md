---
id: ACRED-14
title: Add --cdp-endpoint and ACRED_CDP_ENDPOINT browser binding option
status: done
type: feature
priority: medium
labels: [cdp, cli, mcp, security]
milestone: m2
blocked_by: [ACRED-7, ACRED-8, ACRED-9]
refs: [docs/design.md]
files: [internal/cdp/, internal/cli/]
created: 2026-12-30T19:34:02Z
updated: 2026-12-30T23:55:40Z
---

Add the `--cdp-endpoint` flag and `ACRED_CDP_ENDPOINT` environment variable as a browser binding option in `internal/cdp` and `internal/cli`.

### Design reference
See `docs/design.md` sections **Browser binding**, **Workspaces and shared sessions**, **Interface**, and **Trust boundaries**.

### Requirements
- Resolve the binding in this order (never scanning ports, never falling back):
  1. A flag, `--cdp-endpoint` or `--user-data-dir`. Both together is a usage error.
  2. A variable, `ACRED_CDP_ENDPOINT` or `ACRED_USER_DATA_DIR`. Both set, with no flag, is a usage error.
  3. Default `.acred/profile` under working directory.
- A flag must beat the *other* option's variable, so `urfave/cli` env sources alone are not enough: a checked-in `--user-data-dir` has to win over an exported `ACRED_CDP_ENDPOINT`.
- An endpoint is a loopback URL such as `http://127.0.0.1:9222`, `http://localhost:9222`, `http://[::1]:9222`, or direct loopback `ws://...` WebSocket debugger URL.
- **Security boundary**: validate that the configured endpoint host is strictly loopback (`localhost`, `127.0.0.0/8`, `[::1]`). Reject non-loopback hosts cleanly before making any network connection.
- For `http://` endpoints, query `<endpoint>/json/version` (with short timeout and `ctx`) to read `webSocketDebuggerUrl`, verify the returned WebSocket URL is also loopback, and connect.
- Map unreachable/invalid endpoints to `browser_unavailable` (or usage error for malformed flag syntax).
- Wire `--cdp-endpoint` (env `ACRED_CDP_ENDPOINT`) onto `acred mcp` and every fill command, which ACRED-25 reduces to `acred fill`.

### Verification
- Unit tests with `httptest.NewServer` covering precedence (flag > variable > default, across both options, and both conflicts), HTTP `/json/version` discovery, direct `ws://` loopback dialing, non-loopback rejection (both initial URL and spoofed `webSocketDebuggerUrl`), and unreachable endpoint → `browser_unavailable`.
- Run `task race` and `task ci`.

## Acceptance criteria

- [x] Browser binding takes a flag over either variable and a variable over .acred/profile, rejects two flags or two variables as a usage error, and never falls back
  Evidence: ran c93e322357bc: mise exec go -- go test -count=1 -run 'TestBindingPrecedence|TestMCPEndpoint|TestConnectEndpointUnavailable' ./internal/cli ./internal/cdp # verifier rerun
- [x] HTTP loopback endpoints discover webSocketDebuggerUrl via /json/version and direct ws:// loopback endpoints dial directly
  Evidence: ran c93e322357bc: mise exec go -- go test -count=1 -run 'TestConnectEndpoint$' ./internal/cdp # verifier rerun
- [x] Non-loopback endpoint hosts (both supplied URL and returned webSocketDebuggerUrl) are rejected without connecting off-machine
  Evidence: ran c93e322357bc: mise exec go -- go test -count=1 -run 'TestParseEndpoint|TestConnectEndpointUnavailable' ./internal/cdp # verifier rerun
- [x] acred mcp and every fill command accept --cdp-endpoint and ACRED_CDP_ENDPOINT
  Evidence: ran c93e322357bc: mise exec go bun -- go test -tags browser -count=1 -run 'TestCDPEndpoint|TestBindingPrecedence|TestMCPEndpoint' ./internal/e2e/ ./internal/cli/
- [x] Unit tests pass under task race and task ci
  Evidence: ran c93e322357bc: mise exec -- task ci # verifier rerun

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c93e322357bc: mise exec -- task ci # verifier rerun
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed e349c2ed592f: No test deleted or skipped. TestFill's env/flag assertions moved into TestBindingPrecedence; TestWorkspaces now starts one acred mcp per workspace (binding is taken at start) with the same assertions. task test:browser passed. [Confirmed by the independent verifier at c93e322; landed as c93e322357bcdc7ef002aeb73819a0b6a05301cb, unchanged.]
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed e349c2ed592f: Reviewed diff at 5f0dbbd: docs/design.md binding section, README mcp usage, and --help describe the implemented flags, variables, endpoint rules, and the lost stale-port protection. [Confirmed by the independent verifier at c93e322; landed as c93e322357bcdc7ef002aeb73819a0b6a05301cb, unchanged.]
