---
id: ACRED-98
title: Say that the page was cleared when a page does not answer in time
status: in-progress
type: bug
priority: low
labels: [cdp]
blocked_by: [ACRED-92, ACRED-69]
created: 2026-12-31T23:12:19Z
updated: 2027-01-01T03:50:51Z
---

`page_unresponsive` says that the values may still be in the page, also when the clearing that follows it worked.

### Found so far
- From ACRED-92, which clears after every fill that ends in an error. The message is made in `internal/fill/fill.go` before the clearing runs, and its outcome is dropped.
- ACRED-69 words the failures of the popup. A person who reads that a password may be in the page looks for one.

## Acceptance criteria

- [x] After a call that ran out, the message says that the secret was cleared if the page confirmed it, and that it may still be there if not
  Evidence: ran 531b66b51039: bash -o pipefail -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -count=1 -tags browser -v -run "^(TestAfterDetection|TestInterruptedFillClears|TestPageScript)\$" ./internal/fill | tee /tmp/acred98-verify-SyE8Eh/crit1.log | grep -E "^ *--- PASS: (TestInterruptedFillClears/(cdp|extension)/(timed_out|page_sends_after_it_was_blocked|page_submits_itself)|TestAfterDetection/dialog_at_fill|TestPageScript/(cdp|extension)/restored-code-after-submit)" | wc -l | grep -qx " *11"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 531b66b51039: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 531b66b51039: bash -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go") && test -n "$d" && ! grep -qE "^-func Test|^[+].*(Skip[(]|SkipNow|SkipWithout)" <<<"$d" && test "$(grep -E "^-[^-]" <<<"$d" | grep -vc "name: \"dialog ")" = 0'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 28ae1a1afb32: Read README, docs/, help and comments for claims about the message of page_unresponsive, of a lost connection, and of a secret the page puts back: only docs/design.md (Filling: deadline paragraph) was made untrue and is updated; Cleanup says nothing of put-back values. No command or help text changed.
