---
id: ACRED-104
title: Give the whole command where the popup sends a person to the terminal for an http site
status: done
type: bug
priority: low
created: 2027-01-01T00:50:10Z
updated: 2027-01-02T03:37:07Z
---

For a site over http on another computer, the popup says to use `acred account add`. That command refuses too without `--allow-http`, and says so only then.

### Found so far
- From the second verification of ACRED-69 at e0605e7. The rules for failures in `docs/extension-ui.md` allow a command that the person needs, and forbid advice that needs an option.

### Requirements
- Recommended: let the popup name the command with its option here, since it is the one way to do it, and say in the rules why this is the exception.

## Acceptance criteria

- [x] Following what the popup says for an http site on another computer saves the account without a second refusal
  Evidence: ran c7723d2804b9: sh -c 'mise exec -- go test ./internal/cli -count=1 -run "^TestExtensionSaveHTTPSiteCommand$" -v | grep -c -- "--- PASS: TestExtensionSaveHTTPSiteCommand/" | grep -qx 3'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c7723d2804b9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c7723d2804b9: sh -c 'd=$(git diff 6eaa163^1 6eaa163 -- "*_test.go") && test -n "$d" && ! printf "%s\n" "$d" | grep -qE "^-([^-]|$)|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 3cf75bbbf302: Read by the supervisor: docs/extension-ui.md and docs/design.md match httpSite and checkSites; no command help changes.
