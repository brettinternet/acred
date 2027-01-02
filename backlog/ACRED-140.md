---
id: ACRED-140
title: Have the compiled-program test expect a fill to follow the sign-in to its code
status: todo
created: 2027-01-02T00:01:06Z
updated: 2027-01-02T00:01:06Z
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

- [ ] `task test:compiled` passes, with both tests expecting one `fill` to give the username, the password, and the code and to end `done`. Verify: `mise exec task -- task test:compiled`
- [ ] The tests still show that the server accepted each code, that no output holds the password, the TOTP secret, or a filled code, and that the CLI and the MCP server each sign in. Verify: read the diff of internal/e2e/compiled_linux_test.go against main
- [ ] docs/design.md and docs/development.md describe what `task test:compiled` checks as it is now. Verify: read both against the test

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
