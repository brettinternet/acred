---
id: ACRED-59
title: Sign up and change passwords from the extension
status: in-progress
type: feature
priority: medium
labels: [extension, security]
parent: ACRED-51
blocked_by: [ACRED-49, ACRED-57, ACRED-68]
files:
  - extension/
  - internal/fill/
  - internal/cli/
  - internal/vault/
  - internal/e2e/
  - docs/
created: 2026-12-31T18:05:39Z
updated: 2027-01-01T15:53:13Z
---

Generate a password in the popup, and fill it into a form that sets or changes one.

### Intent
Signing up and changing a password are when people most want a password manager. acred can do the first at the command line, with `--generate-password` and `--only username,new-password`. In the popup, ACRED-68 fills the stored password into a sign-up form, but a person cannot make a new password there or change one.

### Decided
- **Save first, then fill**, as `docs/design.md` has it under Registration. If the site refuses, the account is there to try again with, and the previous password is kept.
- The host makes the password. It does not go through the popup.
- acred fills and the person submits. Such forms have terms, choices, and captchas.

### Found so far
- `new-password` in `internal/fill` finds and fills the inputs that set a password, with many checks. Signing in refuses such a form with `no_field`. For a person, ACRED-68 then fills the new password on a sign-up form, and only the current one on a change form.
- `password` and `new-password` cannot be listed together, because both are the stored value. For a change they are two values: the newest previous password and the stored one. Add this as one operation of a person's fill, not as a combination of `--only`.
- `vault.GeneratePassword` makes 24 characters. A fill refuses if an input's `maxlength` is shorter, and names the limit. The page can be read before the password is made, so the length can fit from the start.
- `save_account` takes `generate_password`. Use the same name in the extension's `save`.
- The access to the tab from the click lasts while the tab stays on the site, so the save and the fill can share it.

### Requirements
- **New account:** the form has "Generate" beside the password. The input then says "Generated when saved", and typing replaces it. If the page has a form that sets a password, saving also fills the username and the new password there, and does not submit.
- **Change:** the account's view has "Change password". One approval covers the save. Then acred fills the old password into the input for the current one, if there is one, and the new one into the others.
- Under `extension.fill: confirm` (ACRED-67), the approval of the save covers the fill that follows it. If the save took no approval, the fill asks as any other. The owner chose this on 2026-12-31. Whichever of the two items is done second builds it.
- Choosing a saved account on such a form goes on doing what ACRED-68 built: it fills what is stored and changes nothing. The fills here leave the focus as it does, and show no `✓`.
- If the page limits the length to between 12 and 23, the password has that length. Under 12 it is refused, with the limit.
- When the fill fails after the save, the message says that the new password is saved, and offers to fill again and to put the old one back.
- An input that is not clearly the current or the new password is not filled, by the rules that exist.
- `docs/design.md` no longer lists changing a password as deferred, and says that agents cannot do it.

### Tests
- A sign-up form with a confirmation, and a change form with current, new, and confirmation, in both orders of saving and failing.
- A change form with three unmarked inputs is refused, and the old password is in none of them.
- A form with `maxlength="16"` gets 16 characters of all four kinds, and the stored password is the same.
- No message to the popup or the worker holds a generated password.

### Out of scope
Submitting, finding a site's page for changing a password, choosing the length or characters, the terminal UI, and changes by agents.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-51, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [x] In the popup a person can save a new account with a generated password and have it filled into the sign-up form
  Evidence: ran 68b42960bda2: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -count=1 -tags browser ./internal/e2e -run "^(TestPersonSignsUp)\$" -v 2>&1); code=$?; echo "$out"; [ $code = 0 ]  && echo "$out" | grep -q -e "--- PASS: TestPersonSignsUp "' # checker run, round 3
- [x] Change password saves a generated password and fills the old and new ones into the site's form, without submitting
  Evidence: ran 68b42960bda2: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -count=1 -tags browser ./internal/e2e -run "^(TestPersonChangesPassword|TestPersonChangesPasswordInAWindow)\$" -v 2>&1); code=$?; echo "$out"; [ $code = 0 ]  && echo "$out" | grep -q -e "--- PASS: TestPersonChangesPassword " && echo "$out" | grep -q -e "--- PASS: TestPersonChangesPasswordInAWindow "' # checker run, round 3
- [x] A form that is unclear, or too short for a safe password, is refused before anything is saved
  Evidence: ran 68b42960bda2: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -count=1 -tags browser ./internal/e2e ./internal/fill -run "^(TestPersonSignsUp|TestPersonChangesPassword|TestPersonFillsAgainAfterAChange|TestSetPassword)\$" -v 2>&1); code=$?; echo "$out"; [ $code = 0 ]  && echo "$out" | grep -q -e "--- PASS: TestPersonSignsUp " && echo "$out" | grep -q -e "--- PASS: TestPersonChangesPassword " && echo "$out" | grep -q -e "--- PASS: TestPersonFillsAgainAfterAChange " && echo "$out" | grep -q -e "--- PASS: TestSetPassword "'
- [x] If the fill fails, the person is told that the new password is saved, and can fill again or put the old one back
  Evidence: ran 68b42960bda2: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -count=1 -tags browser ./internal/e2e -run "^(TestPersonSignsUp|TestPersonChangesPassword|TestPersonFillsAgainAfterAChange|TestPersonChangesPasswordInAWindow|TestPersonChangesTwoPasswordsInTurn)\$" -v 2>&1); code=$?; echo "$out"; [ $code = 0 ]  && echo "$out" | grep -q -e "--- PASS: TestPersonSignsUp " && echo "$out" | grep -q -e "--- PASS: TestPersonChangesPassword " && echo "$out" | grep -q -e "--- PASS: TestPersonFillsAgainAfterAChange " && echo "$out" | grep -q -e "--- PASS: TestPersonChangesPasswordInAWindow " && echo "$out" | grep -q -e "--- PASS: TestPersonChangesTwoPasswordsInTurn "'
- [x] A generated password never enters the popup or the worker unless the person shows it
  Evidence: ran 68b42960bda2: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -count=1 -tags browser ./internal/e2e -run "^(TestPersonSignsUp|TestPersonChangesPassword|TestPersonFillsAgainAfterAChange)\$" -v 2>&1); code=$?; echo "$out"; [ $code = 0 ]  && echo "$out" | grep -q -e "--- PASS: TestPersonSignsUp " && echo "$out" | grep -q -e "--- PASS: TestPersonChangesPassword " && echo "$out" | grep -q -e "--- PASS: TestPersonFillsAgainAfterAChange "' # checker run, round 3

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 68b42960bda2: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 68b42960bda2: sh -c 'base=$(git merge-base main HEAD); git diff --quiet "$base" HEAD --diff-filter=D -- "*_test.go" && ! git diff "$base" HEAD -- "*_test.go" | grep -nE "^-func Test|^\+.*\.Skip(f|Now)?\("' # checker run, round 3
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 68b42960bda2: Read by the implementer on 68b4296: design.md, Signing up and changing a password, says in two sentences which input is the current one and when two new-password inputs are filled, and covers the checks before the save, what is said once the new password was in the page, Fill again under extension.save, which unfilled passwords the worker remembers and until when, windows, lengths and strength. No command help changed.
