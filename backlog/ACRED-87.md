---
id: ACRED-87
title: Fill the current password on a change form with unmarked new ones
status: in-progress
type: feature
priority: low
labels: [extension]
parent: ACRED-51
blocked_by: [ACRED-68]
created: 2026-12-31T20:45:31Z
updated: 2027-01-01T03:47:12Z
---

When a person fills a form that changes a password, and only the current one is marked, nothing is filled.

### Found so far
- Seen by both verifiers of ACRED-68: an input marked `current-password`, followed by two password inputs without a mark, is refused with `ambiguous_field`. The marked one is certain, so a person's fill can take it and leave the others empty, as ACRED-68 does when all are marked.
- An agent's fill stays as it is.

## Acceptance criteria

- [x] From the popup, a form with one input marked current-password and two unmarked password inputs gets the current password only, and nothing is submitted
  Evidence: ran bb06b01f258b: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; out=$(mise exec -- go test -tags browser -count=1 -v -run "^(TestPersonFillsWhatIsAllowed|TestPersonCurrentPassword)\$" ./internal/fill/ ./internal/e2e/ 2>&1); rc=$?; echo "$out" | grep -E -e "--- |^ok|FAIL"; [ $rc = 0 ] && ! echo "$out" | grep -q -e "--- SKIP" && echo "$out" | grep -q -e "--- PASS: TestPersonFillsWhatIsAllowed" && echo "$out" | grep -q -e "--- PASS: TestPersonCurrentPassword/new_and_confirmation" && echo "$out" | grep -q -e "--- PASS: TestPersonCurrentPassword/username_listed_alone"'
- [x] acred fill and the MCP server refuse that form as before
  Evidence: ran bb06b01f258b: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; out=$(mise exec -- go test -tags browser -count=1 -v -run "^TestAgentFillIsNotAPersons\$" ./internal/e2e/ 2>&1); rc=$?; echo "$out" | grep -E -e "--- |^ok|FAIL"; [ $rc = 0 ] && echo "$out" | grep -q -e "--- PASS: TestAgentFillIsNotAPersons/cli" && echo "$out" | grep -q -e "--- PASS: TestAgentFillIsNotAPersons/mcp"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran bb06b01f258b: mise exec -- bl heartbeat --session sup-01a2cd58-acred-87 -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran bb06b01f258b: sh -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go"); echo "$d" | grep -c "^+"; ! echo "$d" | grep -E "^-([^-]|$)|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed bb06b01f258b: By reading: docs/design.md Detection states the rule, including one unmarked input and lists without password; README change-password line and the person table stay true; no help text changed.
