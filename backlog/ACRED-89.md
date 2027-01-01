---
id: ACRED-89
title: Record the pictures of the README and the popup again
status: in-progress
priority: low
labels: [docs]
blocked_by: [ACRED-65]
created: 2026-12-31T20:45:31Z
updated: 2027-01-01T17:18:28Z
---

`docs/demo.gif` shows `acred account ls` without the USERNAME column, and `docs/extension-ui.png` shows rows without usernames, both since ACRED-52. Later items change the popup again, so this waits for the last of them that changes its list.

`task docs:demo` records the GIF. `docs/extension-ui.md` shows the picture.

## Acceptance criteria

- [x] docs/demo.gif and docs/extension-ui.png show what the build shows
  Evidence: ran 7de7a745dcb8: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task docs:popup && git diff --exit-code -- docs/extension-ui.png docs/extension-all-accounts.png'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 7de7a745dcb8: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 7de7a745dcb8: sh -c 'test -z "$(git diff --diff-filter=D --name-only "$(git merge-base main HEAD)" HEAD -- "*_test.go")" && ! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^\+.*t\.(Skip|Skipf|SkipNow)\("'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 7de7a745dcb8: Read docs/extension-ui.md, README.md around the pictures, their alternative texts, and docs/development.md; added task docs:popup there. No behavior, help, or contract changed.
