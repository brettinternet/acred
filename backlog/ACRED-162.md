---
id: ACRED-162
title: Reword what the window of the popup is given in ACRED-81
status: done
created: 2027-01-02T08:00:53Z
updated: 2027-01-02T15:29:22Z
---

The second criterion of ACRED-81 says that the window is given the site and the name only, and nothing that was typed. Since ACRED-61 the window of a new account is also given the address of the sign-in page of the tab, without query and fragment, and the origin of the tab, so that the page to open is kept. Neither is typed or secret, and the documents say so since 6eadf4a. Recommended: reword the criterion to match. Otherwise the window has to ask the host for the page.

## Acceptance criteria

- [x] The owner has chosen, and the second criterion of ACRED-81 and the behavior agree
  Evidence: ran 07abe157b944: bash -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -v ./internal/e2e -run "^TestOpenInWindow$" | grep -- "^--- PASS: TestOpenInWindow"' # The owner chose to reword criterion 2 of ACRED-81, 2027-01-02

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 07abe157b944: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed 07abe157b944: No code, test, or document changed: only the text of a criterion
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 07abe157b944: No code, test, or document changed: only the text of a criterion
