---
id: ACRED-68
title: Fill what a page allows and leave the rest to the person
status: done
type: feature
priority: high
labels: [extension, security]
parent: ACRED-51
blocked_by: [ACRED-62]
files: [internal/fill/, internal/cli/, extension/, internal/e2e/, docs/]
created: 2026-12-31T18:15:54Z
updated: 2026-12-31T21:30:17Z
---

When a person starts a fill and acred cannot safely submit, fill what is clear, put the cursor on what is left, and let the person submit.

### Intent
A refusal suits an agent, which can call again with `only` and `submit`. The popup has neither, so to a person it is a dead end. On a sign-up page the popup says `the page asks for a new password no_field`, although the account that was just saved for that page is one click away from filling it.

The opposite failure is worse, because nobody is told. If a form also asks for something the account lacks, acred submits it anyway, the site refuses it, and the toolbar button shows `✓`.

### Decided
The owner chose this on 2026-12-31, putting ease of use first.
- **No question before a new password is filled.** The person sees the page, and nothing is sent. The cost is that a sign-up page opened by mistake is filled too, and that a page for a forgotten password, which looks like the second step of a sign-up, gets the stored one.
- **On a form that sets or changes a password, the username goes only into an input that the site marks `autocomplete="username"`, and only if there is exactly one.** Otherwise it is left empty and the person types it. Three rounds of telling the input by its words each put the username into another person's input on some form, such as one to invite a friend. Signing in is unchanged.
- An unsent password stays in the page until the person submits or leaves.
- This is for a fill that a person starts, as ACRED-51 defines it. `acred fill` and the MCP server refuse and submit as they do today, and only their refusals say more.

### Found so far
Every page of `task extension:dev` but those under `/trap` was filled on 2026-12-31 with `acred fill`, which shares its fill with the popup:

| Page | Account | Result |
| --- | --- | --- |
| `/register` | any | `no_field` |
| `/combined` | without TOTP | Submitted without the code, which the application answers with 401. Reported as filled and submitted |
| `/login/account` | without the account ID | The same |
| `/formless` | any | `no_submit_control`. In the popup, d934463 now fills it without submitting |

- That commit is the start of this. `answer` in `internal/cli/person.go` fills again with submit off after `no_submit_control`. The refusal of a new password comes from detection too, before a secret is read or a code is reserved, so filling again costs nothing.
- `--only username,new-password` already fills `/register`, with the confirmation, and does not submit. All its checks under Registration in `docs/design.md` then apply here too.
- `no_field` has many meanings, so the code alone cannot say what to do next. Let the page script put that in the refusal, for example `"retry": {"only": ["username", "new-password"], "submit": false}` in its details. The host follows it once for a person. An agent reads it.
- `newOnly` in `internal/fill/page.js` is used in two cases: no current password on the page, which is a sign-up, and a sign-in or change form that also holds a new-password input. The second can be retried with the fields that would have been filled.
- `result.submitted` tells the worker whether to show `✓`. It does not look at it now.

### Requirements
- **A form that sets a password**, with no input for the current one: fill the new password and its confirmation, and the username if exactly one input is marked for it, as decided above.
- **A form with the current password and a new one:** fill the current password, and the username by the same rule. Leave the new ones empty.
- **A form that asks for more:** if the form of the filled fields still shows an empty text input or code that acred has nothing for, fill the rest and do not submit. An optional input counts too, at the cost of one click.
- An input that a person cannot see does not count as empty: one that is off the page, clipped away, `aria-hidden`, or left out of the tab order. Sites hide such inputs to catch robots, and sign-ins there must go on submitting. A search box does not count either.
- Decide this before a secret is read or a code is reserved.
- **After a fill that was not submitted**, close the popup, scroll to and focus the first empty input of the form, or the last one filled if none is empty, and show no `✓`. `✓` means that the form was submitted.
- What acred cannot tell apart is still refused, such as three unmarked password inputs. So is a secret named field whose input shows what is typed.
- A fill is retried once at most. If the second one is refused, show that refusal.
- For agents, the refusal of a new password says how to register, in the message and in `retry`. `docs/design.md` lists `retry` with the other details.
- Keep the choice with the grant in `internal/cli/operations.go` and not in the extension's adapter, so that the terminal UI gets the same. This item puts on the grant whether its client is a person, as ACRED-51 has it, and ACRED-53, ACRED-56, and ACRED-67 use that.
- Add a page to the test application that changes a password, with current, new, and confirmation.
- `docs/design.md` has this as proposed under Filling as a person. Make it the description of what is built, and update `docs/extension-ui.md`.

### Tests
From the popup, with the test application. Each looks at the values in the page and at what was posted:
- `/register`, the change form, `/combined` without TOTP, and `/login/account` without the ID are filled as above, and nothing is posted.
- `/login` with a hidden trap input is still submitted.
- The same pages with `acred fill` give the results they give today.

### Out of scope
Making a password and saving it (ACRED-59), going on to the next page (ACRED-55), the words of the refusals that remain, and choosing a field by hand.

### Check by hand
The check that needs a person is a `Human:` entry of ACRED-51, named for this item, so that this one does not wait for it. Reword it there if this work changes what it should do.

## Acceptance criteria

- [x] In the popup and with the shortcut, a saved account fills a sign-up form's new password and confirmation, and the username if exactly one input is marked autocomplete="username", and nothing is submitted; without one the username is put into no input
  Evidence: ran f32c62b243f0: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v -run "^(TestPersonFillsWhatIsAllowed|TestPersonUsername)\$" ./internal/e2e/ ./internal/fill/ 2>&1) || { printf "%s\n" "$out"; exit 1; }; printf "%s\n" "$out"; printf "%s\n" "$out" | grep -q -- "--- PASS: TestPersonFillsWhatIsAllowed" && printf "%s\n" "$out" | grep -q -- "--- PASS: TestPersonUsername"'
- [x] On a form that changes a password, only the current one is filled, with the username by the same rule, and nothing is submitted
  Evidence: ran f32c62b243f0: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v -run "^(TestPersonFillsWhatIsAllowed|TestPersonUsername)\$" ./internal/e2e/ ./internal/fill/ 2>&1) || { printf "%s\n" "$out"; exit 1; }; printf "%s\n" "$out"; printf "%s\n" "$out" | grep -q -- "--- PASS: TestPersonFillsWhatIsAllowed" && printf "%s\n" "$out" | grep -q -- "--- PASS: TestPersonUsername"'
- [x] A form that asks for something the account does not have, such as a code or an account ID, is filled and not submitted, and an input hidden from people does not keep a sign-in from being submitted
  Evidence: ran f32c62b243f0: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v -run "^TestPersonFillsWhatIsAllowed\$" ./internal/e2e/ 2>&1); printf "%s\n" "$out"; printf "%s\n" "$out" | grep -q -- "--- PASS: TestPersonFillsWhatIsAllowed"'
- [x] After a fill that was not submitted the popup closes, the next empty input has the focus, and the toolbar button shows no ✓
  Evidence: ran f32c62b243f0: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -v -run "^TestPersonFillsWhatIsAllowed\$" ./internal/e2e/ 2>&1); printf "%s\n" "$out"; printf "%s\n" "$out" | grep -q -- "--- PASS: TestPersonFillsWhatIsAllowed"'
- [x] acred fill and the MCP server refuse and submit as before, and the refusal of a new password says how to register, in its message and its details
  Evidence: ran f32c62b243f0: sh -c 'out=$(CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -v -run "^TestAgentFillIsNotAPersons\$" ./internal/e2e/ 2>&1); printf "%s\n" "$out"; printf "%s\n" "$out" | grep -q -- "--- PASS: TestAgentFillIsNotAPersons"'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran f32c62b243f0: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran f32c62b243f0: sh -c 'd=$(git diff "$(git merge-base main HEAD)" HEAD -- "*_test.go" internal/chrometest) && ! printf "%s\n" "$d" | grep -E "^-([^-]|$)|^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed f32c62b243f0: Independent verifier read README, docs, help, and comments at be2a6e6 and passed. The rebase to f32c62b left the patch identical (git range-diff).
