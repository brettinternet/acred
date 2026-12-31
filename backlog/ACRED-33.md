---
id: ACRED-33
title: Test and document Chromium-family browsers beyond Chrome
status: done
type: test
priority: medium
labels: [cdp, tooling, docs]
milestone: m2
blocked_by: [ACRED-14]
refs: [docs/design.md]
files:
  - internal/chrometest/
  - .taskfiles/cli.yaml
  - .github/workflows/ci.yaml
  - docs/design.md
  - docs/development.md
created: 2026-12-31T00:04:09Z
updated: 2026-12-31T01:21:46Z
---

Test acred against Chromium-family browsers other than Google Chrome, starting with ungoogled Chromium, and say in the documentation which ones are tested.

### Intent
The design claims that any Chromium-based browser honoring `--user-data-dir` and `--remote-debugging-port` fits, but only Chrome is tested routinely. Chromium matters beyond that claim: Chrome-branded builds ignore `--load-extension` (checked on Chrome 159), so Chromium is the browser the extension tasks will be tested in.

### Found so far
On macOS 27.2.1 (arm64) with ungoogled Chromium 159.0.8154.107, `CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium task test:browser` passes: the page script tests and the end-to-end sign-ins through Chrome DevTools MCP 1.17.0 and Playwright MCP 0.0.88, both headless. Nothing had to change.

### Design reference
See `docs/design.md` sections **Platforms** and **Verified**.

### Requirements
- Browser discovery in `internal/chrometest` finds Chromium at its standard locations on macOS (`/Applications/Chromium.app`) and Linux after it has looked for Chrome. `CHROME_PATH` still overrides it.
- CI runs the browser tests against Chrome and against Chromium on Linux.
- By hand, with ungoogled Chromium started headed with a fixed debugging port and driven by Chrome DevTools MCP through `--browserUrl`: the CLI and `acred mcp` sign in to the test application through `--cdp-endpoint` (ACRED-14).
- `acred doctor` (ACRED-30) reports the product and version the browser gives, with no list of supported products: the contract is the two flags.
- `docs/design.md` names the browsers and versions tested under **Platforms** and **Verified**, and `docs/development.md` says how to run the browser tests against another browser.
- Test Edge or Brave when one is at hand, and record the result. Neither is required.

### Out of scope
Electron applications, Chrome on Android, Chrome's approval-based debugging of the everyday profile, and browsers that do not speak CDP.

### Verification
- `task test:browser` with and without `CHROME_PATH`, on a machine with both browsers and with Chromium alone.
- The CI run for both browsers.

## Acceptance criteria

- [x] The browser tests find Chromium at its standard macOS and Linux locations when Chrome is absent, and CHROME_PATH still overrides discovery
  Evidence: ran 4133b38c4684: sh /var/folders/jp/1mwx72h172955139pth4h8800000gn/T/tmp.ZIeIt8DPb0/discovery.sh # Verifier: asserted picks on macOS (sandbox-exec) and Linux (stubs, offline debian:13): absent, Chromium alone, both, CHROME_PATH set, missing, empty. No browser started; script in a temp dir.
- [x] CI runs the browser tests against Chrome and against Chromium on Linux
  Evidence: ran 4133b38c4684: docker run --rm --pull=never --network=none -v /Users/brett/dev/me/acred/.worktrees/acred-33-chromium:/repo:ro -w /repo rhysd/actionlint:latest .github/workflows/ci.yaml # Verifier: read plus actionlint; action v2.2.0 source read at the pinned SHA; snapshot 1739867 reports 159.0.8154.0. Not run on GitHub (accepted).
- [x] The CLI and acred mcp sign in through --cdp-endpoint to a headed ungoogled Chromium started by hand and driven by Chrome DevTools MCP
  Evidence: ran 4133b38c4684: sh /var/folders/jp/1mwx72h172955139pth4h8800000gn/T/tmp.ZIeIt8DPb0/headed.sh # Verifier: headed run, once; requires non-headless Chrome/159.0.8154.107 and TestByHand PASS.
- [x] docs/design.md names the browsers and versions tested, and docs/development.md says how to test against another browser
  Evidence: ran 4133b38c4684: sh -c 'rg -q "ungoogled Chromium 159 on macOS" docs/design.md && rg -q "Debian 13 container .*Chromium 156" docs/design.md && rg -q "^CHROME_PATH=.* task test:browser" docs/development.md && mise exec -- task check:format' # Verifier: claims compared with observed runs and linux.log.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 4133b38c4684: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 4133b38c4684: git diff --quiet main HEAD -- '*_test.go' # Verifier: no test file changed; the diff to internal/chrometest changes only discovery order and messages.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 4133b38c4684: Docs and task descriptions reviewed against the diff; design.md changes only Platforms and Verified and settles no new contract; no command help changed.
