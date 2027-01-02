---
id: ACRED-140
title: Have the compiled-program test expect a fill to follow the sign-in to its code
status: done
created: 2027-01-02T00:01:06Z
updated: 2027-01-02T00:14:16Z
---

CI run 53217634133 on 2dee4b2 is red on ubuntu-latest in `task test:compiled` alone, in both of its tests (internal/e2e/compiled_linux_test.go):

- `TestCompiledProgram`, line 408: `fill` answered `"filled":["username","password","totp"],"submitted":true,"steps":2,"ended":"done"`, want `[username password]`.
- `TestCompiledProgramFileStore`, line 510: the same answer, want `"filled":["username","password"]`.

Cause: df80614 (`feat(fill): follow a sign-in through all its pages`) made one `fill` go on past the password to the code. The tests of the popup and of a scanned code were changed for that (c2c090f, a89ce86), this one was not. It runs only in Docker on a Mac and after the browser tests on CI, which failed first in the run before, so it was not seen.

docs/design.md, under "Checked with `task test:compiled`", still says "a two-step sign-in" and "signs in to the test application with it in two steps".

### To keep

- The test signs in twice with one alias so that the MCP fill takes a period the CLI's did not, and counts 2 passwords and 2 codes the server accepted. Keep what it shows: no password, secret, or filled code in any output, and that each code was accepted.
- Whatever `test:compiled` does after the failing line has not run since df80614. It may hide more failures.

## Acceptance criteria

- [x] `task test:compiled` passes, with both tests expecting one `fill` to give the username, the password, and the code and to end `done`. Verify: `mise exec task -- task test:compiled`
  Evidence: ran c3dade04d9eb: mise exec task -- task test:compiled
- [x] The tests still show that the server accepted each code, that no output holds the password, the TOTP secret, or a filled code, and that the CLI and the MCP server each sign in. Verify: read the diff of internal/e2e/compiled_linux_test.go against main
  Evidence: ran c3dade04d9eb: mise exec task -- task test:compiled # Each test expects one fill to give username, password, and code, 2 steps, done. Kept in the diff: 2 passwords and 2 codes accepted (1 each with the file store), noSecrets and the filled-code search over all output, sign-ins by the CLI and by acred mcp.
- [x] docs/design.md and docs/development.md describe what `task test:compiled` checks as it is now. Verify: read both against the test
  Evidence: ran c3dade04d9eb: rg -n 'one `fill`' docs/design.md docs/development.md # Read both against the test. design.md: each sign-in is one fill followed from the password page to the code page, both accepted; the file-store sign-in is one fill, code included. development.md says the same of the CLI and acred mcp.

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c3dade04d9eb: mise exec task -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c3dade04d9eb: git diff --stat main -- internal/e2e # Read the diff: both tests are kept with no skip, and the fill check is stricter (all three fields, steps 2, ended done). Gone are only the second fill and the wait for the code page between the two, which one fill now passes through.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 7438e077708a: Read the merged diff on main against internal/e2e/compiled_linux_test.go: only the two descriptions of task test:compiled changed, and both match the test (one fill, code included, 2 steps, done). No command, help text, or contract changed; README does not mention this test.
