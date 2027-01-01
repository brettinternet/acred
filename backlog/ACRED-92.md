---
id: ACRED-92
title: Clear a cancelled fill that was not to submit
status: in-progress
type: bug
priority: medium
labels: [security, cdp]
created: 2026-12-31T22:17:12Z
updated: 2027-01-01T00:58:41Z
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

- [x] A fill that is cancelled after it wrote a secret and before it ended leaves no secret in the page, whether or not it was to submit
  Evidence: ran e81e7aff6d6a: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium sh -c 'out=$(mise exec go bun -- go test -tags browser -count=1 -v -run "TestInterruptedFillClears|TestScriptErrorClears|TestCancelClears|TestAfterDetection" ./internal/fill) || { printf "%s\n" "$out" | tail -40; exit 1; }; ! printf "%s\n" "$out" | grep -e "--- SKIP" && [ "$(printf "%s\n" "$out" | grep -cE -e "--- PASS: TestInterruptedFillClears/(cdp|extension)/")" = 18 ]'
- [x] A fill that was not to submit and ended without an error leaves its values in the page
  Evidence: ran e81e7aff6d6a: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium sh -c 'out=$(mise exec go bun -- go test -tags browser -count=1 -v -run "TestPageScript/.*/formless_no_submit|TestAfterDetection/no_submit_leaves_values" ./internal/fill) && [ "$(printf "%s\n" "$out" | grep -cE -e "--- PASS: (TestPageScript/(cdp|extension)/formless_no_submit|TestAfterDetection/no_submit_leaves_values) ")" = 3 ] && mise exec go bun -- go test -tags browser -count=1 -run "^TestPersonFillsWhatIsAllowed$" ./internal/e2e'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran e81e7aff6d6a: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran e81e7aff6d6a: sh -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go") && [ -n "$d" ] && ! printf "%s\n" "$d" | grep -E "^-func Test|^\+.*t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran e81e7aff6d6a: mise exec -- task check:format # Verifier read design.md (dialog paragraph, Cleanup) and tui.md sentence by sentence against browser and pty probes on e81e7af; the command checks formatting only
