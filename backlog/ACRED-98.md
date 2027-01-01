---
id: ACRED-98
title: Say that the page was cleared when a page does not answer in time
status: in-progress
type: bug
priority: low
labels: [cdp]
blocked_by: [ACRED-92, ACRED-69]
created: 2026-12-31T23:12:19Z
updated: 2027-01-01T04:37:53Z
---

`page_unresponsive` says that the values may still be in the page, also when the clearing that follows it worked.

### Found so far
- From ACRED-92, which clears after every fill that ends in an error. The message is made in `internal/fill/fill.go` before the clearing runs, and its outcome is dropped.
- ACRED-69 words the failures of the popup. A person who reads that a password may be in the page looks for one.

## Acceptance criteria

- [x] After a call that ran out, the message says that the secret was cleared if the page confirmed it, and that it may still be there if not
  Evidence: ran 177a9a095b26: bash -o pipefail -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -tags browser -v -run "^(TestAfterDetection|TestInterruptedFillClears|TestPageScript)\$" ./internal/fill | grep -E "^ *--- PASS: (TestInterruptedFillClears/(cdp|extension)/(timed_out|page_sends_after_it_was_blocked|page_submits_itself|code_written_back)|TestAfterDetection/dialog_at_fill|TestPageScript/(cdp|extension)/code-kept-hidden)" | wc -l | grep -qx " *13"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 177a9a095b26: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 177a9a095b26: bash -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -qE "^-func Test|^[+].*t[.]Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 177a9a095b26: Read README, docs/, help and comments for claims about the message of page_unresponsive, of a lost connection, of a withheld account, and of a secret left in the page: docs/design.md (Filling: deadline paragraph) was made untrue and is updated; the ACRED-103 sentence (whether values may still be in it) and extension-ui.md stay true. No command or help text changed.
