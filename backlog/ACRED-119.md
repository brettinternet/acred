---
id: ACRED-119
title: Ask the browser for its version once in a test run
status: in-progress
type: bug
priority: medium
created: 2027-01-01T04:03:51Z
updated: 2027-01-01T04:10:54Z
---

A browser test sometimes fails before it begins, with `signal: killed` and no more. `SkipWithoutExtensions` in `internal/chrometest/extension.go` runs the browser with `--version` for every test, and something kills that process.

### Found so far
- Twice on 2026-12-31, on a Mac with many browsers running: `TestStoppedHostClears/hangup` (`stop_test.go:97`) and `TestFillRefusesWhereAcredCannotAsk` (`approve_test.go:184`), both after 0.00s, and both in a process whose test before had just ended. Run again, they pass.
- What kills it is not known. The command alone ran 300 times without a failure, no crash report was written, and no agent was seen to kill browsers.

### Requirements
- Ask for the version once in a test process, since it does not change.
- An error says which command failed, so that the next one can be told from a failure of acred.
- Do not try again on a failure of the browser itself or of a test.

## Acceptance criteria

- [x] The browser tests run the browser with --version at most once in a process, and a failure of that command names it
  Evidence: ran e04004b311cd: sh -c 'set -eu; d=$(mktemp -d); printf "%s\n" "#!/bin/sh" "[ \"\$1\" != --version ] || { echo x >>\"\$0.n\$F\"; [ -z \"\$F\" ] || exit 1; }" "exec /Applications/Chromium.app/Contents/MacOS/Chromium \"\$@\"" >>$d/c; chmod +x $d/c; r="^(TestPageCannotFillOrList|TestContentScriptAsksNothing|TestPopupTextSize)\$"; F= CHROME_PATH=$d/c go test -tags browser -count=1 -v -run "$r" ./internal/e2e 2>&1 | tee -a $d/pass | grep -E "^(--- |FAIL|ok)"; [ $(grep -c "^--- PASS" $d/pass) = 3 ]; n=$(grep -c x $d/c.n); echo "--version calls: $n"; [ $n = 1 ]; F=1 CHROME_PATH=$d/c go test -tags browser -count=1 -v -run "$r" ./internal/e2e 2>&1 | tee -a $d/fail | grep -E -e --version -e "^(--- |FAIL|ok)"; [ $(grep -c "$d/c --version: exit status 1" $d/fail) = 3 ]; n=$(grep -c x $d/c.n1); echo "--version calls when it fails: $n"; [ $n = 1 ]'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran e04004b311cd: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran e04004b311cd: sh -c 'set -eu; base=$(git merge-base main HEAD); git diff --stat "$base" HEAD; [ -z "$(git diff --name-only "$base" HEAD -- "*_test.go")" ]; [ "$(git grep -c "t\.Skip" "$base" -- internal/chrometest | cut -d: -f2-)" = "$(git grep -c "t\.Skip" HEAD -- internal/chrometest | cut -d: -f2-)" ]'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed e04004b311cd: Change is confined to internal/chrometest/extension.go (test support); no behavior, command, help, or design contract changed. Searched README, docs/, comments for --version/CHROME_PATH: docs/development.md and design.md statements remain true.
