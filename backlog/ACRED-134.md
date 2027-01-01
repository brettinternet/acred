---
id: ACRED-134
title: Start the browser of a test again when it hangs
status: done
type: bug
priority: medium
labels: [tooling, cdp]
created: 2027-01-01T16:46:15Z
updated: 2027-01-01T18:11:50Z
---

Now and then the headless Chromium of a browser test never opens its debugging port, and the test fails after 30 seconds with "Chrome did not start: no browser is running with profile …". It ends a run of 12 to 20 minutes, and with it a merge.

### Seen
- 2027-01-01, twice in two full runs of `task test:browser` on different branches, both in `TestFollowSignIn/cdp` (`internal/e2e/follow_test.go:87`), with Chromium 159 on macOS and a load of 8 to 12 on 18 cores. The same tests pass when they are run again.
- Three headless browsers of tests, with profiles `acred-chrome-…` in the temporary directory and no parent, were left running for 12 to 20 hours. They may be such browsers, or ones whose test program was killed.

### To find out
- What the browser does in that state: its standard error, whether its process lives, and what its profile has. `internal/chrometest` drops its output today.
- Whether it comes of the many browsers that are started one after another, or of two at once.

### Requirements
- The cause is fixed where it is ours. Where it is the browser's, `internal/chrometest` ends the hung one and starts another, once, with a line in the log of the test.
- A start that fails says what the browser wrote.
- No test browser outlives the test program that started it, also when that is killed.

## Acceptance criteria

- [x] A browser that does not open its debugging port is ended and started once more, and the log of the test says so
  Evidence: ran 73c78ab0b93f: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v -run "^TestStartAgain$" ./internal/chrometest/ | grep -- "--- PASS: TestStartAgain"' # TestStartAgain: a fake browser hangs on the first start; the log says it is started once more
- [x] A browser that does not start at all fails the test with what it wrote
  Evidence: ran 73c78ab0b93f: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v -run "^TestStartFails$" ./internal/chrometest/ | grep -- "--- PASS: TestStartFails"' # TestStartFails: a browser that exits or hangs fails the test with what it wrote, after two tries
- [x] No browser of a test outlives its test program, also when that is killed
  Evidence: ran 73c78ab0b93f: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v -run "DiesWithTestProgram$" ./internal/chrometest/ | grep -c -- "--- PASS: .*DiesWithTestProgram" | grep -x 2' # SIGKILL of the test program ends its browsers, running and hung; also passed on Linux with Debian Chromium in a container

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 73c78ab0b93f: mise exec task -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 73c78ab0b93f: sh -c 'b="$(git merge-base main HEAD)"; test -z "$(git diff --diff-filter=D --name-only "$b" HEAD)" && ! git diff "$b" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*t\.Skip"' # No test file deleted, no test removed or skipped
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 73c78ab0b93f: Read by the supervisor on the landed commit: docs/development.md says that a test browser is started once more and none outlives its test program, which is what internal/chrometest does.
