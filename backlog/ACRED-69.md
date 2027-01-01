---
id: ACRED-69
title: Explain failures in the popup in plain words
status: done
type: feature
priority: medium
labels: [extension]
parent: ACRED-51
blocked_by: [ACRED-68, ACRED-41]
files:
  - extension/
  - internal/fill/
  - internal/cli/
  - internal/vault/
  - internal/e2e/
  - docs/
created: 2026-12-31T18:15:54Z
updated: 2027-01-01T00:49:55Z
---

Say in the popup what went wrong and what the person can do, without codes or advice meant for a program.

### Intent
A failure in the popup is the message that an agent gets, between the account's name and an error code: `development: the page asks for a new password no_field`. The code means nothing to a person, the name repeats the row that has the focus, and advice such as "retry with submit off" or "name the field to fill" is about options that the popup does not have.

### Decided
- The popup shows no error code. Codes stay in the CLI, over MCP, and in what the host answers.
- The name is shown only when no row has it, as after a removal or on another site.
- One message for everyone where it can be right for everyone. A message says what is wrong. Advice that needs an option goes where the options are: the text of the CLI and the details of the error.

### Found so far
- `fail` in `extension/ui.js`, as it was before ACRED-41 moved the extension to TypeScript, puts the name, message, and code together, for the list, the form, and the settings.
- The messages come from `internal/fill/page.js`, `internal/fill/fill.go`, `internal/cli/person.go`, and `internal/vault`. `payloadOf` makes the error document that all clients share.
- ACRED-68 removes the two that people meet most, on sign-up pages and on pages without a form.

### Requirements
- Go through every failure that a fill, a save, a removal, or a listing can show in the popup, and write down for each what the person reads and can do. Start with these:

| Now | In the popup |
| --- | --- |
| `account "work" has no totp` | This account has no TOTP secret. |
| `no password, username, or verification code field on the page` | No sign-in form on this page. |
| `more than one password field on the page` | acred cannot tell which password field to fill. |
| `the form does not pass browser validation and no submit was seen; …` | The form is not complete. Finish it, then fill again. |
| `the page navigated or closed before the fill finished` | The page changed. Try again. |

- If a password may still be in the page, or a change may have been made, the message goes on saying so.
- A message fits the two lines that the popup keeps for it, unless it carries a path or a command that the person needs.
- A failure without a message of its own shows the one that acred gave.
- `docs/extension-ui.md` and its picture show failures without the code.

### Out of scope
New codes, other languages, and the names of things, which ACRED-62 settles.

## Acceptance criteria

- [x] No failure shown in the popup, its form, or the settings has an error code, and the account's name is there only when no row shows it
  Evidence: ran e0605e738cbf: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser ./internal/e2e -count=1 -run 'TestPerson|TestUnexpectedFailure|TestChangeOutlivesItsPopup|TestFormNeverSubmitsNatively|TestPopup'
- [x] No message in the popup gives advice that needs an option of the CLI or of the MCP tool
  Evidence: ran e0605e738cbf: sh -c '! rg -n "^\s*\"[^\"]*(--[a-z]|submit o(n|ff)|name the fields? to fill)[^\"]*\",$|msg: .*--allow" internal/cli/person.go && ! rg -n "(refuse|none|several)\(.*(--[a-z]|submit o(n|ff)|name the fields? to fill)[^\"]*\"\)" internal/fill/page.js && rg -q "\"retry with submit off\"" internal/fill/page.js && rg -q "details\[\"advice\"\]" internal/fill/fill.go && ! rg -q "advice" extension'
- [x] The CLI and the MCP server still give the code, and the advice an agent needs to try again
  Evidence: ran e0605e738cbf: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- go test -tags browser ./internal/e2e ./internal/cli ./internal/fill -count=1 -run 'TestAgentFillIsNotAPersons|TestPageScript|Error|Report|TestTUITabs|Agents'
- [x] Every failure that a fill, a save, a removal, or a listing can show in the popup was gone through, and docs/extension-ui.md says how one is worded
  Evidence: ran e0605e738cbf: sh -c 'rg -q "^## Failures" docs/extension-ui.md && ! rg -q "followed by its code" docs/extension-ui.md'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran e0605e738cbf: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran e0605e738cbf: sh -c '! git diff "$(git merge-base main HEAD)" -- "*_test.go" | rg "^-func Test|^\+.*t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran e0605e738cbf: mise exec -- task check:format
