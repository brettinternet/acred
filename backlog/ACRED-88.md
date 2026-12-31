---
id: ACRED-88
title: Show direction marks in names and usernames in the popup
status: done
type: bug
priority: low
labels: [extension, security]
parent: ACRED-51
blocked_by: [ACRED-41]
created: 2026-12-31T20:45:31Z
updated: 2026-12-31T23:19:19Z
---

A username with an invisible direction mark, such as U+202E, is drawn reordered in the popup, so it can read as another one.

### Found so far
- Seen by the verifier of ACRED-52. The list at the terminal quotes such text, by `hidesCharacters` in `internal/cli/account_fields.go`. The popup sets it as `textContent` in `extension/popup.js`, which is safe from markup but not from reordering.
- New names may not hold such characters, but usernames may, and an account of an earlier build may have such a name.

## Acceptance criteria

- [x] A username or name that holds U+202E or another invisible format character is shown in the popup so that the character is visible and the rest keeps its order
  Evidence: ran f346f6061cf7: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run '^TestPopupUsernames$' ./internal/e2e/

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran f346f6061cf7: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran f346f6061cf7: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^\+.*\.Skip|^-func Test" && test -z "$(git diff --diff-filter=D --name-only "$(git merge-base main HEAD)" HEAD)"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed f346f6061cf7: Verify: PASS @ f346f60 by an independent verifier, by reading; one phrase of docs/extension-ui.md on accessible names is to be made exact by ACRED-69.
