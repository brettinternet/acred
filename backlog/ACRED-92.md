---
id: ACRED-92
title: Clear a cancelled fill that was not to submit
status: in-progress
type: bug
priority: medium
labels: [security, cdp]
created: 2026-12-31T22:17:12Z
updated: 2026-12-31T23:39:03Z
---

A fill that is stopped while it runs leaves the password in the page if it was not going to submit, and the terminal UI then says "Cancelled".

### Found so far
Seen by the verifier of ACRED-44, with a page whose input handler blocks for 1.5 seconds. `q`, `esc`, SIGHUP, and a closed terminal left the password in the page for `F` with only `password`, and for `enter` on a page without a form. Without such a page the window is about 50 ms.

`Filler.Fill` in `internal/fill/fill.go` clears the secret fields in a deferred call only if `submit` is set. `docs/design.md` says the same, so this is a change of the contract, for every client.

### Requirements
- A fill that a cancelled call or a script error interrupts clears the secret fields it wrote, whether or not it was to submit.
- A fill that ended leaves its values, as now.
- `docs/design.md` and `docs/tui.md` say so.

## Acceptance criteria

- [ ] A fill that is cancelled after it wrote a secret and before it ended leaves no secret in the page, whether or not it was to submit
- [x] A fill that was not to submit and ended without an error leaves its values in the page
  Evidence: ran d285deebe922: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium sh -c 'out=$(mise exec go bun -- go test -tags browser -count=1 -v -run "TestPageScript/.*/formless_no_submit|TestAfterDetection/no_submit_leaves_values" ./internal/fill) && [ "$(printf "%s\n" "$out" | grep -cE -e "--- PASS: (TestPageScript/(cdp|extension)/formless_no_submit|TestAfterDetection/no_submit_leaves_values) ")" = 3 ] && mise exec go bun -- go test -tags browser -count=1 -run "^TestPersonFillsWhatIsAllowed$" ./internal/e2e'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran d285deebe922: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran d285deebe922: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran d285deebe922: mise exec -- task check:format
