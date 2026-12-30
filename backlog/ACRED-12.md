---
id: ACRED-12
title: Build First Milestone E2E test app and Chrome/MCP verification suite
status: done
type: test
priority: high
labels: [cdp, mcp, totp, security]
milestone: m1
blocked_by: [ACRED-8, ACRED-9]
refs: [docs/design.md]
files: [internal/e2e/, .taskfiles/cli.yaml, mise.toml]
created: 2026-12-30T19:34:02Z
updated: 2026-12-30T23:09:50Z
---

Build the self-contained First Milestone test web application and automated end-to-end verification suite exercising `acred` via CLI and MCP alongside Chrome DevTools MCP and headless Playwright MCP.

### Design reference
See `docs/design.md` sections **First milestone**, **Workspaces and shared sessions**, **Fill and submit**, and **Verified**.

### Requirements

#### 0. How acred runs in these tests
The store must not be the user's keychain, and an unsigned macOS build has no store at all. Run the CLI and the MCP server in process through the ACRED-8 dependency seam with a `vault.MemoryStore`, and start the browser tools as subprocesses with the test acting as their MCP client. Do not add a flag or variable to the shipped binary that swaps the store. ACRED-13 covers the signed binary with the real keychain.

#### 1. Local test application (`internal/e2e`)
Serve deterministic HTTP test pages on loopback:
- Approved origin (loopback port A): two-step login flow (Step 1: username + password form → Step 2: TOTP verification form validating RFC 6238 code against the test seed → authenticated landing page), plus routes for:
  - identifier-first form, open shadow DOM form, buttonless form, self-submitting SPA form, multi-box TOTP form, and form-less fields;
  - mid-fill redirect/navigation trap (navigates to unapproved origin or reloads between origin check and fill).
- Make the application runnable on its own, so ACRED-13 can use it.
- Unapproved origin (loopback port B): looks like a login page on a different port/origin.

#### 2. Automated E2E verification scenarios
Add these to `task test:browser` from ACRED-6, which `ci.yaml` already runs. Pin bun in `mise.toml` and exact versions of both MCP packages. `task ci` does not need Chrome:
1. **Two-step login + TOTP via CLI and `acred mcp`**, driven once by Chrome DevTools MCP and once by headless Playwright MCP using `.acred/profile` + `--remote-debugging-port=0`; assert accessibility/DOM snapshots taken by either tool after each fill contain neither the password nor the TOTP code.
2. **Origin & navigation protection**: after a redirect to the unapproved origin, a fill without a target returns `no_matching_tab`, and one naming that tab returns `origin_not_allowed`. A navigation landing between the origin check and fill aborts with `navigated` without leaking secrets. To hit that window reliably, reserve the current TOTP step first, then navigate while the fill waits for the next one.
3. **Workspace isolation & stale port file**: two separate workspace directories (simulating two Git worktrees) with identical `.acred/profile` configuration each fill only their own browser; a stale `DevToolsActivePort` (exited browser or wrong GUID) is refused with `browser_unavailable`.
4. **Concurrent TOTP queue**: two concurrent TOTP fills for one account are served in different time periods (both succeed with distinct codes).
5. **Multi-tab disambiguation**: two tabs open on the same allowed origin fail with `ambiguous_tab` (returning candidate IDs/URLs/titles) without `--target`, and succeed when retried with an explicit page target ID or tab target ID.

### Verification
- Run the E2E suite against real headless Chrome, Chrome DevTools MCP, and Playwright MCP; record concrete command output as evidence.
- Run `task ci` to ensure default unit/race/smoke checks stay green.

## Acceptance criteria

- [x] Local test web app serves two-step password + TOTP login on an approved loopback origin, unapproved origin on a second port, and mid-fill navigation trap
  Evidence: ran 865f7e83845e: sh -c 'mise exec bun -- bun install --frozen-lockfile --cwd internal/e2e/testdata/mcp && mise exec go bun -- go test -tags browser -count=1 -v -run '\''^(TestTwoStepLogin|TestOriginAndNavigation|TestAppPages)$'\'' ./internal/e2e/'
- [x] E2E tests verify two-step login and TOTP via both CLI and acred mcp with Chrome DevTools MCP and headless Playwright MCP, asserting post-fill snapshots contain neither password nor code
  Evidence: ran 865f7e83845e: sh -c 'mise exec bun -- bun install --frozen-lockfile --cwd internal/e2e/testdata/mcp && mise exec go bun -- go test -tags browser -count=1 -v -run '\''^TestTwoStepLogin$'\'' ./internal/e2e/'
- [x] E2E tests verify that after a redirect to the unapproved origin a fill returns no_matching_tab without a target and origin_not_allowed with one, and that mid-fill navigation returns navigated without writing secrets to the new document
  Evidence: ran 865f7e83845e: sh -c 'mise exec bun -- bun install --frozen-lockfile --cwd internal/e2e/testdata/mcp && mise exec go bun -- go test -tags browser -count=1 -v -run '\''^TestOriginAndNavigation$'\'' ./internal/e2e/'
- [x] E2E tests verify two workspace directories each fill only their own .acred/profile browser and a stale DevToolsActivePort fails with browser_unavailable
  Evidence: ran 865f7e83845e: sh -c 'mise exec bun -- bun install --frozen-lockfile --cwd internal/e2e/testdata/mcp && mise exec go bun -- go test -tags browser -count=1 -v -run '\''^TestWorkspaces$'\'' ./internal/e2e/'
- [x] E2E tests verify two concurrent TOTP fills for one account receive codes from distinct periods
  Evidence: ran 865f7e83845e: sh -c 'mise exec bun -- bun install --frozen-lockfile --cwd internal/e2e/testdata/mcp && mise exec go bun -- go test -tags browser -count=1 -v -run '\''^TestConcurrentTOTP$'\'' ./internal/e2e/'
- [x] E2E tests verify two tabs on the same origin return ambiguous_tab without target and succeed with an explicit page or tab target ID
  Evidence: ran 865f7e83845e: sh -c 'mise exec bun -- bun install --frozen-lockfile --cwd internal/e2e/testdata/mcp && mise exec go bun -- go test -tags browser -count=1 -v -run '\''^TestMultiTab$'\'' ./internal/e2e/'
- [x] task ci passes cleanly
  Evidence: ran 865f7e83845e: task ci

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 865f7e83845e: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 865f7e83845e: sh -c '! git diff main...HEAD -- "*_test.go" | grep -E "^-func Test|^-.*\{page:|^\+.*t\.Skip\("'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 8d53296afd77: docs/development.md describes test:browser, internal/e2e and testapp as implemented; no command help, README, or design contract changed [Confirmed by the independent verifier at 865f7e8; landed as 865f7e83845eb28a250b4efa36a057084af900ef, unchanged.]
