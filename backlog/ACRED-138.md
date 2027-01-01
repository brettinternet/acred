---
id: ACRED-138
title: Keep a code that looks like a time in the browser log from failing a test
status: in-progress
priority: low
created: 2027-01-01T19:28:13Z
updated: 2027-01-01T21:24:32Z
---

TestExtensionWithoutCDP failed once in a run of task test:browser with "text holds a secret", and passed 3 of 3 alone with no change. The text it showed was only what Chromium writes about its display link, with lines such as [95685:506914187:0101/101313.757508:ERROR:...].

Likely cause, not confirmed: noSecrets (internal/e2e/secrets_test.go) looks for the six digits of a code anywhere in the text, and the process numbers and times in those lines are long runs of digits that can hold them. Found in the work on ACRED-133.

## Acceptance criteria

- [x] The cause is shown, by a log line that holds the digits of a code
  Evidence: ran 1cb3034475c9: sh -c 'mise exec go bun -- go test -tags browser -count=1 -run "^TestSecretCheck$" -v ./internal/e2e | grep "^--- PASS: TestSecretCheck"'
- [x] Such a line fails no test, and a code that the browser or host does write still does
  Evidence: ran 1cb3034475c9: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; out=$(mise exec go bun -- go test -tags browser -count=1 -run "^(TestSecretCheck|TestExtensionWithoutCDP)$" -v ./internal/e2e) && echo "$out" | grep -E "^(=== RUN|--- |ok|FAIL)" && test "$(echo "$out" | grep -cE "^--- PASS: (TestSecretCheck|TestExtensionWithoutCDP) ")" = 2'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 1cb3034475c9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 1cb3034475c9: sh -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" "*.test.*") && test "$(echo "$d" | grep -c "^-[^-]")" = 1 && ! echo "$d" | grep -E "^\+.*Skip" && test -z "$(git diff --name-status --diff-filter=D "$(git merge-base main HEAD)" HEAD)"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 1cb3034475c9: sh -c 'test "$(git diff --name-only "$(git merge-base main HEAD)" HEAD | sort | tr "\n" " ")" = "internal/e2e/extension_test.go internal/e2e/secrets_test.go "'
