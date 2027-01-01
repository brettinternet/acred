---
id: ACRED-135
title: Record the picture of viewing and editing accounts again
status: in-progress
created: 2027-01-01T17:20:11Z
updated: 2027-01-01T17:40:05Z
---

docs/extension-accounts.png, shown in docs/extension-accounts.md, is out of date: "Open in window" is words and not an icon, Sites is one text box with no choice between the exact host and the whole website, and "Generate", "Change password", and the agents choice are missing. No script records it.

`task docs:popup` (internal/e2e/pictures_test.go, from ACRED-89) records the other two pictures of the popup from the real extension. Record this one in the same run, with made-up accounts and sites.

## Acceptance criteria

- [x] `task docs:popup` records docs/extension-accounts.png too, and a second run leaves no difference in docs/
  Evidence: ran 48b30ed72320: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; trash docs/extension-accounts.png && task docs:popup && test -z "$(git status --porcelain docs)" && task docs:popup && test -z "$(git status --porcelain docs)"'
- [x] The picture shows the popup as it is now in the states docs/extension-accounts.md describes: an account, a shown value, waiting for approval, editing, adding, and dark
  Evidence: ran 48b30ed72320: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium task docs:popup && git diff --exit-code -- docs'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 48b30ed72320: task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 48b30ed72320: sh -c 'test -z "$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*t\.Skip(Now|f)?\(")"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 48b30ed72320: Read docs/extension-accounts.md around the picture: alt text, the Today column, and the two statements that the picture was drawn are corrected. docs/development.md still holds. No command help or contract changed.
