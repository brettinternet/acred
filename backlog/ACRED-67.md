---
id: ACRED-67
title: Optionally approve each sign-in from the browser
status: in-progress
type: feature
priority: medium
labels: [extension, security, config]
parent: ACRED-47
blocked_by: [ACRED-53]
refs: [docs/extension-accounts.md]
files:
  - internal/cli/
  - internal/fill/
  - internal/confirm/
  - schema/config.schema.json
  - docs/
created: 2026-12-31T18:15:21Z
updated: 2027-01-01T03:30:44Z
---

Let a person have each sign-in from the browser approved with Touch ID or the login password. It is off unless they turn it on.

### Intent
Filling from the popup asks for nothing, so whoever sits down at an unlocked Mac can sign in to every account. Other password managers lock themselves, or can ask for a fingerprint first. The owner decided on 2026-12-31 that this is an option and off by default, because asking each time would slow down the main thing acred does.

Design: `docs/extension-accounts.md`, section Settings.

### Decided
- `extension.fill` in the configuration file is `allow`, the default, or `confirm`. There is no `deny`: without filling there is no reason to install the extension.
- It governs what a person starts in the browser: the popup, the shortcut, and the menu of the page. Agents have a setting for each account (ACRED-53). The two do not add up: a fill is a person's or an agent's.
- It is not a lock, and the documentation says so. `acred fill` in a terminal does not ask, and whoever can open one can also change the file.
- The terminal UI does not have it, for the reason in `docs/tui.md` under Over SSH.

### Found so far
- ACRED-53 puts a question into `Filler.Fill`, after the origin and the fields were checked and before a TOTP step is reserved or the secret is read, by a hook in `fill.Options`. Use that hook.
- `answer` in `internal/cli/person.go` fills a second time, with submit off, when the first ends with `no_submit_control`. If the page has no form, the first is refused before the hook. If its button stays disabled, the first has already asked. One approval must cover both.
- `Dependencies.approve` asks one question at a time, waits two minutes, and reads the setting again after the answer.
- `saveSetting` and `saveKey` are the pattern for the setting: `internal/cli/config.go`, `schema/config.schema.json`, which a test compares with it, and the line of `acred doctor` in `internal/cli/extension.go`. ACRED-50 adds `extension.reveal` in the same way.
- `confirm.Change` and its `Text` make the line.
- The popup may close behind the question. The worker carries a fill on without it.

### Requirements
- The line names the account and the page: `fill the account "work" on https://github.com`.
- When it is declined, unanswered, or impossible, the fill is refused with `not_permitted`, and no secret is read, no command runs, and no code is reserved. On Linux there is no way to ask, so `confirm` refuses, and the message says so.
- After the approval the page and its fields are checked again before anything is read.
- One approval covers a sign-in, with the further pages of it once a fill follows them (ACRED-55).
- A fill that follows a save in the same action (ACRED-59) is covered by the approval of that save. If the save took none, the fill asks. The owner chose this on 2026-12-31. Whichever of the two items is done second builds it.
- A bad value is refused without being repeated, and nothing is filled until it is mended. `acred doctor` shows the setting and where it comes from.
- The extension's settings page does not have it, because an agent that debugs the browser could turn it off there.

### Tests
- Without the setting nothing is asked.
- Under `confirm`, declined: no secret is read, no command runs, no code is reserved, and the page is as it was.
- A page without a form and one whose button stays disabled each ask once.
- A page that moves to another site while the person is asked gets nothing.
- An agent's fill over the socket is not asked about by this setting.

### Out of scope
An approval that lasts for several sign-ins, a lock after some time, a setting for each account, and asking on Linux.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-47, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [x] extension.fill is allow by default, which asks for nothing, and confirm asks outside the browser before each sign-in from the popup, the shortcut, or the menu of the page
  Evidence: ran ee07a9cae519: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; out=$(mise exec -- go test -count=1 -tags browser ./internal/e2e -run "^(TestPersonApprovesEachSignIn|TestFillRefusesWhereAcredCannotAsk)$" -v 2>&1); code=$?; echo "$out"; [ $code = 0 ] && echo "$out" | grep -q -e "--- PASS: TestPersonApprovesEachSignIn" && echo "$out" | grep -q -e "--- PASS: TestFillRefusesWhereAcredCannotAsk" && mise exec -- go test -count=1 ./internal/confirm ./internal/cli -run '\''TestTextShowsTheWholeChange|TestConfig'\'''
- [x] Under confirm the question names the account and the page, and without the approval no secret is read, no command runs, no code is reserved, and the page is unchanged
  Evidence: ran a8c4304628f0: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; out=$(go test -count=1 -tags browser ./internal/e2e -run "^(TestPersonApprovesEachSignIn|TestFillRefusesWhereAcredCannotAsk)$" -v 2>&1); code=$?; echo "$out"; [ $code = 0 ] && echo "$out" | grep -q -e "--- PASS: TestPersonApprovesEachSignIn" && echo "$out" | grep -q -e "--- PASS: TestFillRefusesWhereAcredCannotAsk" && go test -count=1 ./internal/confirm ./internal/cli -run '\''TestTextShowsTheWholeChange|TestConfig'\'''
- [x] One sign-in asks once, on a page without a form or with a button that stays disabled too
  Evidence: ran ee07a9cae519: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; out=$(mise exec -- go test -count=1 -tags browser ./internal/e2e -run "^(TestPersonApprovesEachSignIn|TestFillRefusesWhereAcredCannotAsk)$" -v 2>&1); code=$?; echo "$out"; [ $code = 0 ] && echo "$out" | grep -q -e "--- PASS: TestPersonApprovesEachSignIn" && echo "$out" | grep -q -e "--- PASS: TestFillRefusesWhereAcredCannotAsk" && mise exec -- go test -count=1 ./internal/confirm ./internal/cli -run '\''TestTextShowsTheWholeChange|TestConfig'\'''
- [x] It asks about no fill of an agent, and an agent that debugs the browser cannot turn it off from the extension
  Evidence: ran ee07a9cae519: sh -c 'export CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium; out=$(mise exec -- go test -count=1 -tags browser ./internal/e2e -run "^(TestPersonApprovesEachSignIn|TestFillRefusesWhereAcredCannotAsk)$" -v 2>&1); code=$?; echo "$out"; [ $code = 0 ] && echo "$out" | grep -q -e "--- PASS: TestPersonApprovesEachSignIn" && echo "$out" | grep -q -e "--- PASS: TestFillRefusesWhereAcredCannotAsk" && ! grep -rnE '\''extension\.fill|AskPerson|ask_person'\'' extension --include='\''*.ts'\'' --include='\''*.html'\'' --exclude-dir=node_modules'
- [x] The published schema, acred doctor, and docs/design.md say what the setting is, that a terminal does not ask, and that confirm refuses where acred cannot ask
  Evidence: ran ee07a9cae519: sh -c 'h=/tmp/acred67-verify/doctor && mise exec -- go build -o /tmp/acred67-verify/doctor/acred ./cmd/acred && mkdir -p "$h/Library/Application Support/Chromium" "$h/.config/chromium" "$h/.config/acred" && printf "store:\n  type: file\n  path: %s/vault\n  key-file: %s/key\nextension:\n  fill: confirm\n" "$h" "$h" > "$h/.config/acred/config.yaml" && env -i HOME=/tmp/acred67-verify/doctor /tmp/acred67-verify/doctor/acred extension install && env -i HOME=/tmp/acred67-verify/doctor /tmp/acred67-verify/doctor/acred doctor | grep "extension.fill confirm (file), which asks before a fill from the browser, not before one at a terminal" && mise exec -- go test -count=1 ./internal/cli -run TestConfig && grep -q "wherever acred cannot ask, as on Linux. It is not a lock: acred fill in a terminal" schema/config.schema.json && grep -q "It is not a lock. \`acred fill\`" docs/design.md && grep -q "Declined, unanswered, or impossible to ask, as on Linux" docs/design.md'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran ee07a9cae519: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran ee07a9cae519: sh -c 'base=$(git merge-base main HEAD); git diff --quiet "$base" HEAD --diff-filter=D -- "*_test.go" && ! git diff "$base" HEAD -- "*_test.go" | grep -nE "^-func Test|^\+.*\.Skip(f|Now)?\("'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed a8c4304628f0: Read README, docs/design.md, extension-ui.md, extension-accounts.md, schema and doctor text against the code; statements made false by the setting were qualified, including after a reviewer pass; the follow-save and multi-page parts are still marked proposed. No command help names the setting.
