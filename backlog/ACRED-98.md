---
id: ACRED-98
title: Say that the page was cleared when a page does not answer in time
status: in-progress
type: bug
priority: low
labels: [cdp]
blocked_by: [ACRED-92, ACRED-69]
created: 2026-12-31T23:12:19Z
updated: 2027-01-01T03:28:15Z
---

`page_unresponsive` says that the values may still be in the page, also when the clearing that follows it worked.

### Found so far
- From ACRED-92, which clears after every fill that ends in an error. The message is made in `internal/fill/fill.go` before the clearing runs, and its outcome is dropped.
- ACRED-69 words the failures of the popup. A person who reads that a password may be in the page looks for one.

## Acceptance criteria

- [x] After a call that ran out, the message says that the secret was cleared if the page confirmed it, and that it may still be there if not
  Evidence: ran 62b3a51fd480: bash -o pipefail -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -tags browser -v -run "^(TestAfterDetection|TestInterruptedFillClears)\$" ./internal/fill | grep -E "^ *--- PASS: (TestInterruptedFillClears/(cdp|extension)/(timed_out|page_sends_after_it_was_blocked|page_submits_itself)|TestAfterDetection/dialog_at_fill)" | wc -l | grep -qx " *9"'

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
