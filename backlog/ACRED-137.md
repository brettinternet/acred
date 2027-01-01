---
id: ACRED-137
title: Fill a confirmation shown as text in German, French, and Spanish
status: in-progress
created: 2027-01-01T17:46:20Z
updated: 2027-01-01T22:33:44Z
---

A form that sets a password and shows its confirmation as type=text, as with a "Show password" switch, gets the new password in the other inputs, and the confirmation stays empty when its words are German, French, or Spanish. newInputs in internal/fill/page.js knows a repeated password by repeatsPassword, which has English words only. It also serves ordinary fills and registration.

ACRED-133 added the words of the four languages for the inputs of type password (says and kindWords in the same file). Found in its work.

## Acceptance criteria

- [x] A type=text confirmation beside a new password is filled with it, or the form is refused before anything is saved, when its label or name is one of: "Passwort bestätigen", "Passwort wiederholen", "Confirmer le mot de passe", "Répétition du mot de passe", "Confirmar contraseña", "Confirmar clave de acceso", "Vuelva a escribir su clave", "Volver a escribir la contraseña", "Volver a introducir la contraseña", "Repetí tu contraseña", "Repetición de contraseña", "Repetición de clave", "Reingreso de contraseña", "Confirmación de clave", "Confirmación de la clave", "Confirmación de nueva clave", "Verificación de clave", "Verificación de contraseña de acceso", "Verificación de password", confirmarclave, repetirclave, confirmacion_clave, clave_confirmation, verificacion_password, passwordVerificacion. Other wording is a known limit.
  Evidence: ran bbebfcc30183: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v ./internal/fill/ -run "TestRepeatedPasswordWords|TestSetPassword|TestPersonUsername|TestPersonCurrentPassword" > .acred137.log 2>&1; r=$?; tail -5 .acred137.log; grep -q -- "--- PASS: TestRepeatedPasswordWords" .acred137.log && grep -q -- "--- PASS: TestSetPassword/de-shown-confirm" .acred137.log && grep -q -- "--- PASS: TestSetPassword/fr-shown-confirm" .acred137.log && ! grep -q -- "--- SKIP" .acred137.log || r=1; trash .acred137.log; exit $r'
- [x] A type=text input beside a new password gets no password and does not stop the fill when it is a code or something else: "Verificación", "Clave de verificación", "Clave de confirmación", "Clave de seguridad", "Clave dinámica", name=verificacion, name=clave_confirmacion, and a repeated email
  Evidence: ran bbebfcc30183: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v ./internal/fill/ -run "TestRepeatedPasswordWords|TestSetPassword/es-shown-email-confirm" > .acred137.log 2>&1; r=$?; tail -5 .acred137.log; grep -q -- "--- PASS: TestRepeatedPasswordWords" .acred137.log && grep -q -- "--- PASS: TestSetPassword/es-shown-email-confirm" .acred137.log || r=1; trash .acred137.log; exit $r'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran bbebfcc30183: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran bbebfcc30183: sh -c 'base=$(git merge-base main HEAD); ! git diff --diff-filter=D --name-only "$base" HEAD | grep . && test "$(git diff "$base" HEAD -- "*_test.go" | grep -cE "^-[^-]")" = 1 && git diff "$base" HEAD -- "*_test.go" | grep -E "^-[^-]" | grep -qF "w.Header().Set(\"Content-Type\", \"text/html\")" && ! git diff "$base" HEAD -- "*_test.go" | grep -E "^\+.*Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed bbebfcc30183: Read by hand against repeatsPassword in page.js: docs/design.md, Registration, states the word order rule for clave, the words that stop it, where verificación, repetición, reingreso, vérification, and répétition count, and that wording acred does not know is not recognized, so the confirmation stays empty. README, docs/development.md, and command help say nothing of these words.
