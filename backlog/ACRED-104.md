---
id: ACRED-104
title: Give the whole command where the popup sends a person to the terminal for an http site
status: in-progress
type: bug
priority: low
created: 2027-01-01T00:50:10Z
updated: 2027-01-01T03:37:56Z
---

For a site over http on another computer, the popup says to use `acred account add`. That command refuses too without `--allow-http`, and says so only then.

### Found so far
- From the second verification of ACRED-69 at e0605e7. The rules for failures in `docs/extension-ui.md` allow a command that the person needs, and forbid advice that needs an option.

### Requirements
- Recommended: let the popup name the command with its option here, since it is the one way to do it, and say in the rules why this is the exception.

## Acceptance criteria

- [x] Following what the popup says for an http site on another computer saves the account without a second refusal
  Evidence: ran 6ee1429d759e: sh -c 'mise exec -- go test ./internal/cli -count=1 -run "^TestExtensionSaveHTTPSiteCommand$" -v 2>&1 | grep -c -- "--- PASS: TestExtensionSaveHTTPSiteCommand/" | grep -qx 3'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 6ee1429d759e: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 6ee1429d759e: sh -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -qE "^-([^-]|$)|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 6ee1429d759e: Read README, docs, help and comments for http/account add: docs/extension-ui.md Failures now states the exception (option and site in the message), docs/design.md extension save bullet links to it, checkSites comment corrected. Nothing else spoke of the old wording. Two-line claim measured in the real popup (Chromium) at 11.25px and 15px. task test:browser passes at 6ee1429.
