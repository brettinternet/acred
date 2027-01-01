---
id: ACRED-122
title: Say that the connection was lost, not that the page changed
status: in-progress
type: bug
priority: medium
created: 2027-01-01T04:27:03Z
updated: 2027-01-01T05:38:19Z
---

When the connection to the debugging port is lost during a fill, acred says `navigated`, that the page changed, and to try again. The password may still be in the page, and nothing says so.

### Found so far
- By the verifier of ACRED-98, by trying it over CDP. Over the extension, and in the popup, the message says that the values may still be in the page.
- ACRED-98 added `fill.ErrLost` for a connection that is lost, which the extension uses, and `leaves` in `internal/fill/fill.go` adds what is left in the page. `realmErr` in `internal/cdp` maps a closed connection to `ErrGone`.

### Requirements
- A lost connection is told apart from a page that was left or a tab that was closed, which stay `navigated`.
- The message does not say to try again without saying what may be in the page.

## Acceptance criteria

- [x] A fill over CDP whose connection is lost says so, and whether the values may still be in the page
  Evidence: ran 4c789364bd6d: sh -c 'mise exec go -- go test -count=1 -run "^(TestFillConnectionLost|TestAfterDetection|TestCallReleasedBySocketClose)$" ./internal/cdp ./internal/fill && o=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v -run "^TestConnectionLost$/^cut" ./internal/fill); s=$?; echo "$o"; [ $s = 0 ] && echo "$o" | grep -q -- "--- PASS: TestConnectionLost/cut " && echo "$o" | grep -q -- "--- PASS: TestConnectionLost/cut_from_the_tab "'
- [x] A page that navigates and a tab that is closed are still reported as navigated
  Evidence: ran 4c789364bd6d: sh -c 'mise exec go -- go test -count=1 -run "^(TestCallGone|TestCallReleasedByDetach|TestCallReleasedBySocketClose)$" ./internal/cdp && o=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v -run "^TestConnectionLost$/^(navigated|closed)" ./internal/fill); s=$?; echo "$o"; [ $s = 0 ] && [ "$(echo "$o" | grep -c -- "    --- PASS: TestConnectionLost/")" = 5 ]'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 4c789364bd6d: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 4c789364bd6d: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 4c789364bd6d: Read README, docs/ and help for statements on lost connections and navigated: none made false. docs/design.md says how a lost connection is told from a closed tab, over both endpoint kinds, the identifier-only step, and that a quitting browser cannot be told from closed tabs. No command or help change.
