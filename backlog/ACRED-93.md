---
id: ACRED-93
title: Keep the popup open when the extension stops before a fill starts
status: done
type: bug
priority: medium
labels: [extension]
created: 2026-12-31T22:17:12Z
updated: 2026-12-31T22:55:45Z
---

The popup can close as if a fill succeeded when none ran, and one failure says more than it should.

### Found so far
Read by the verifier of ACRED-41, not reproduced.
- In `extension/popup.ts`, the click on an account ignores the error that `send({ op: "fill" })` returns when the worker stops before it answers. `follow()` then reaches a new worker, which says that nothing runs and nothing failed, and the popup closes, which is how it shows success. Before ACRED-41 the popup stayed open.
- In `extension/person.ts`, a fill that fails unexpectedly before the host is asked says that values may still be in the page, though none were written.

## Acceptance criteria

- [x] When the worker stops before it answers a fill, the popup stays open and shows an error
  Evidence: ran 45bd4666548c: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -v -run "^TestUnexpectedFailure$" ./internal/e2e/ | tee /dev/stderr | grep -q -- "^--- PASS: TestUnexpectedFailure "'
- [x] A fill that fails before acred is asked does not say that values may be in the page
  Evidence: ran 45bd4666548c: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -v -run "^TestUnexpectedFailure$" ./internal/e2e/ | tee /dev/stderr | grep -q -- "^--- PASS: TestUnexpectedFailure "'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 45bd4666548c: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 45bd4666548c: sh -c 'd=$(git diff -U0 main...HEAD -- "*_test.go" "*.test.ts") || exit 1; gone=$(git diff --diff-filter=D --name-only main...HEAD) || exit 1; test -n "$d" && test -z "$gone" && ! printf "%s\n" "$d" | grep -E "^\+.*(Skip|//go:build|testing\.Short)" && ! printf "%s\n" "$d" | grep -E "^-[^-]" | grep -vE "^-[[:space:]]*//" | grep -vF "p.shows(t, alias+\": the extension failed\", acrederr.BrowserUnavailable)"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 45bd4666548c: Verify: PASS @ 838f555 by an independent verifier, by reading; the rebase onto main changed nothing of this item's own diff.
