---
id: ACRED-100
title: Keep a page's words out of acred's errors
status: in-progress
type: bug
priority: low
labels: [security]
blocked_by: [ACRED-83]
created: 2027-01-01T00:39:59Z
updated: 2027-01-01T02:34:06Z
---

An error that a script of the page throws reaches the message of acred, so a hostile page can put words in front of an agent.

### Found so far
- Seen by the verifier of ACRED-83, with a passkey fill: a page that overwrites what the passkey script uses makes it throw, and the fill fails with `page script: Uncaught Error: ...` and the text of the page. That script runs in the world of the page. Registering has the same.
- `page.js` runs in an isolated world, which the page cannot reach. Check whether any of its errors, or one from CDP or the extension, can still carry text of the page.

### Requirements
- No message, detail, or log of acred holds text that a page chose, over CDP or through the extension. A script that failed is said in words of acred. The origin and the descriptions in `details.found` stay, as `docs/design.md` has them.
- If the thrown text is worth having for a bug report, say so and how a person can get it, without an agent being given it.

## Acceptance criteria

- [x] A page that makes a script of acred throw gets none of its text into an error, over the CLI, MCP, and the extension
  Evidence: ran a0aada34025e: bash -c 'set -o pipefail; CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser -count=1 -v ./internal/e2e -run PageWords | grep -e "--- PASS: TestPageWordsStayOutOfExtensionErrors"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran a0aada34025e: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran a0aada34025e: bash -c '! git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*t\.Skip"' # Two existing assertions follow the new contract: TestCallException now wants exactly 'the page script failed at fill' (stricter), and TestScriptErrorClears builds its fake error in the new wording. Nothing deleted or skipped.
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran a0aada34025e: grep -c 'No failure repeats what a script in a page threw' docs/design.md # docs/design.md, MCP section, now states that nothing thrown is repeated, the wording, and how a person sees it in DevTools. No command, flag, or help text changed; README says nothing about script errors.
