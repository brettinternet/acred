---
id: ACRED-137
title: Fill a confirmation shown as text in German, French, and Spanish
status: in-progress
created: 2027-01-01T17:46:20Z
updated: 2027-01-01T21:44:24Z
---

A form that sets a password and shows its confirmation as type=text, as with a "Show password" switch, gets the new password in the other inputs, and the confirmation stays empty when its words are German, French, or Spanish. newInputs in internal/fill/page.js knows a repeated password by repeatsPassword, which has English words only. It also serves ordinary fills and registration.

ACRED-133 added the words of the four languages for the inputs of type password (says and kindWords in the same file). Found in its work.

## Acceptance criteria

- [x] A confirmation of type text that says in German, French, or Spanish that it repeats the password is filled with the new password, or the form is refused before anything is saved
  Evidence: ran 608e0ce5c6ad: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v ./internal/fill/ -run "TestRepeatedPasswordWords|TestSetPassword|TestPersonUsername|TestPersonCurrentPassword" > .acred137.log 2>&1; r=$?; tail -5 .acred137.log; grep -q -- "--- PASS: TestRepeatedPasswordWords" .acred137.log && grep -q -- "--- PASS: TestSetPassword/de-shown-confirm" .acred137.log && grep -q -- "--- PASS: TestSetPassword/fr-shown-confirm" .acred137.log && ! grep -q -- "--- SKIP" .acred137.log || r=1; trash .acred137.log; exit $r'
- [x] An input of type text that does not say so gets no password
  Evidence: ran 608e0ce5c6ad: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v ./internal/fill/ -run "TestRepeatedPasswordWords|TestSetPassword/es-shown-email-confirm" > .acred137.log 2>&1; r=$?; tail -5 .acred137.log; grep -q -- "--- PASS: TestRepeatedPasswordWords" .acred137.log && grep -q -- "--- PASS: TestSetPassword/es-shown-email-confirm" .acred137.log || r=1; trash .acred137.log; exit $r'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 608e0ce5c6ad: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 608e0ce5c6ad: sh -c 'base=$(git merge-base main HEAD); ! git diff --diff-filter=D --name-only "$base" HEAD | grep . && test "$(git diff "$base" HEAD -- "*_test.go" | grep -cE "^-[^-]")" = 1 && git diff "$base" HEAD -- "*_test.go" | grep -E "^-[^-]" | grep -qF "w.Header().Set(\"Content-Type\", \"text/html\")" && ! git diff "$base" HEAD -- "*_test.go" | grep -E "^\+.*Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 608e0ce5c6ad: Read by hand against page.js: docs/design.md, Registration, states the languages, words written together and the limit of an unknown word run into a name, when clave counts and the five words that stop it, and when vérification, verificación, and pass count. TestRepeatedPasswordWords has cases for each but the unknown word. README, docs/development.md, and command help say nothing of these words.
