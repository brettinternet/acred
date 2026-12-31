---
id: ACRED-30
title: Add acred doctor to report what is missing and the next step
status: done
type: feature
priority: medium
labels: [cli, tooling]
milestone: m2
blocked_by: [ACRED-14]
refs: [docs/design.md]
files:
  - internal/cli/
  - internal/cdp/
  - internal/vault/
  - README.md
  - docs/design.md
created: 2026-12-31T00:03:52Z
updated: 2026-12-31T02:38:38Z
---

Add `acred doctor`, which reports whether the selected store and browser are usable, why not, and what to do next.

### Intent
acred depends on pieces it does not start: a secret store and a browser someone else launched. When one is missing, a fill fails with `store_unavailable` or `browser_unavailable`, and the cause (an unsigned macOS build, no session bus, a stale port file, a browser started without the two flags) has to be worked out from the message. One command should name the missing piece and the fix, so that setup in an unfamiliar environment is one run of `doctor` and not a debugging session.

### Design reference
See `docs/design.md` section **Planned: doctor**, and **Browser binding**, **Platforms**, and **Interface** for the failure codes.

### Requirements
- `acred doctor [--json]`, accepting the browser binding flags that `fill` accepts.
- A store check: the store's name, how it was selected, and whether it answers a metadata listing. It never calls `Store.Get`. It maps failures to `store_unavailable` and `store_denied` and gives a fix for each cause acred can tell apart: an unsigned or unprofiled build on macOS, no D-Bus session bus, no Secret Service provider, no default collection, a locked collection whose prompt was dismissed.
- A browser check: the binding and its source (flag, variable, or default), then whether the browser answers. For a profile directory it tells apart a missing directory, a missing `DevToolsActivePort`, and a port file whose browser is gone. For an endpoint it tells apart a refused connection and a host that is not loopback. On success it reports the browser's product and version and the number of open pages, and no page URL.
- Each check is `{"name", "status", "code", "message", "fix", "details"}` with status `ok`, `warn`, or `fail`; `code` is the stable failure code when one applies, and `fix` is a command or setting the user can act on as written.
- `--json` prints `{"checks":[…]}`. Exit status 0 when no check failed and 1 otherwise.
- It checks only the selected store and the selected binding. It never scans ports, starts a browser, reads a secret, or tries another store. It may name an alternative in a `fix`.
- It is not an MCP tool: tool errors already carry the facts an agent needs.
- Later tasks add their own checks: the configuration file (ACRED-31), the file store (ACRED-32), and the extension (ACRED-34).

### Out of scope
Fixing anything, and an interactive setup wizard.

### Verification
- Unit tests over fake stores and browsers for every cause listed above, including a store whose `Get` fails the test if called.
- `task ci`, and by hand on macOS with the signed bundle, an unsigned build, and a profile with a stale port file.

## Acceptance criteria

- [x] acred doctor reports the selected store and the browser binding, how each was selected, and ok, warn, or fail for each
  Evidence: ran eafec7f72458: task test PKG=./internal/cli -- -count=1 -run Doctor
- [x] Every failing check carries a stable code and a fix the user can act on as written, for each cause the task lists
  Evidence: ran eafec7f72458: sh -c 'task test PKG="./internal/cli ./internal/cdp ./internal/vault" -- -count=1 && sh scripts/test-linux-keyring.sh' # By hand: changed fixes run as printed in sh and zsh (keyring ones against real gnome-keyring in a container, browser restart with headless Chrome).
- [x] The exit status is 0 only when no check failed, and --json prints the checks document
  Evidence: ran eafec7f72458: task test PKG=./internal/cli -- -count=1 -run Doctor
- [x] doctor never reads a secret, starts a browser, scans ports, or probes a store or browser other than the selected one
  Evidence: ran eafec7f72458: task test PKG=./internal/cli -- -count=1 -run Doctor

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran eafec7f72458: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran eafec7f72458: sh -c '! git diff main...HEAD -- "*_test.go" | grep -E "^-func Test|^[+].*[.]Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed df6280f29426: Read the diff: docs/design.md Doctor table and text match the changed causes and warnings; README and help describe only what ships. [Confirmed by the independent verifier at ef5ee23; landed as eafec7f7245892a4e2acaefa51f6b538efe0fe3a, with the recheck's three small findings fixed by the supervisor.]
