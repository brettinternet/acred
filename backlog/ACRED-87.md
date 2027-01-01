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
updated: 2027-01-01T03:38:15Z
---

When a person fills a form that changes a password, and only the current one is marked, nothing is filled.

### Found so far
- Seen by both verifiers of ACRED-68: an input marked `current-password`, followed by two password inputs without a mark, is refused with `ambiguous_field`. The marked one is certain, so a person's fill can take it and leave the others empty, as ACRED-68 does when all are marked.
- An agent's fill stays as it is.

## Acceptance criteria

- [x] From the popup, a form with one input marked current-password and two unmarked password inputs gets the current password only, and nothing is submitted
  Evidence: ran 846559ddd022: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; log=$(mktemp /tmp/acred87-v2.EczBfJ/ac1.XXXXXX); mise exec -- go test -tags browser -count=1 -v ./internal/fill/ >>"$log" 2>&1; fill=$?; mise exec -- go test -tags browser -count=1 -v -run "^(TestPerson|TestPopup|TestTUI|TestContentScript|TestPageCannot)" ./internal/e2e/ >>"$log" 2>&1; e2e=$?; echo "fill=$fill e2e=$e2e log=$log"; grep -E -e "^ *--- (FAIL|SKIP)|^ok|^FAIL" "$log"; [ $fill = 0 ] && [ $e2e = 0 ] && grep -q -e "--- PASS: TestPersonFillsWhatIsAllowed" "$log" && grep -q -e "--- PASS: TestPersonCurrentPassword/new_and_confirmation" "$log"'
- [x] acred fill and the MCP server refuse that form as before
  Evidence: ran 846559ddd022: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; base=$(mktemp -d /tmp/acred87-v2.EczBfJ/ac2.XXXXXX); git archive "$(git merge-base main HEAD)" | tar -x -C "$base" && cp internal/e2e/person_test.go "$base/internal/e2e/person_test.go" || exit 1; rc=0; for tree in . "$base"; do out=$(cd "$tree" && mise exec -- go test -tags browser -count=1 -v -run "^TestAgentFillIsNotAPersons\$" ./internal/e2e/ 2>&1) || rc=1; echo "== $tree"; echo "$out" | grep -E -e "--- |^ok|FAIL"; echo "$out" | grep -q -e "--- PASS: TestAgentFillIsNotAPersons/cli" && echo "$out" | grep -q -e "--- PASS: TestAgentFillIsNotAPersons/mcp" || rc=1; done; exit $rc'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 846559ddd022: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 846559ddd022: sh -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go"); echo "$d" | grep -c "^+"; ! echo "$d" | grep -E "^-([^-]|$)|^\+.*\.Skip"' # verifier rerun: 116 added test lines, none removed or skipped
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 846559ddd022: By reading: docs/design.md Detection states the widened person's-fill rule; README line on change-password pages and the person table stay true; no help text describes the refused case.
