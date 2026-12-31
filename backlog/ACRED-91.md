---
id: ACRED-91
title: Prefer the input that the site marks for the username
status: in-progress
type: bug
priority: medium
labels: [cdp, extension]
parent: ACRED-51
blocked_by: [ACRED-68]
created: 2026-12-31T21:29:24Z
updated: 2026-12-31T22:12:45Z
---

With one input marked `autocomplete="username"` in the form, the username can still go into another one, which stands closer to the password.

### Found so far
Seen by the verifier of ACRED-68, in round 4:
- `<input autocomplete="username"><input type="email" name="invite[email]">` and two new passwords: `--only username,new-password`, by the CLI or over MCP, fills `invite[email]` and leaves the marked input empty. This is older than ACRED-68, but the refusal of a new password now recommends that very call in `details.retry`. With `--submit` the form is then sent like that.
- Signing in does the same with an invite input next to the password.
- A person's fill of a form that sets or changes a password has it right: `ownUsername` in `internal/fill/page.js`. The general search is `before.findLast(isUsername)` and `before.at(-1)` there.

### Requirements
- The input marked `autocomplete="username"` is the username input, for every client, when signing in and with `--only`, if all of this holds:
  - the password is in a `form` element, and exactly one input of that form that a person can see is marked, counting inputs of every type;
  - that input is of type text, email, or tel, and is not a code;
  - it comes before the password, or before the first new password, with no other password input between them.
- Otherwise everything stays as it is. A page without `form` elements, or a form with a sign-in part and a sign-up part, gives no way to tell which part a mark belongs to. The first verification found the username put into the wrong part there, where it had been right.
- `details.retry` lists `username` for an agent only if that call puts it into a marked input.
- `docs/design.md` says so under Detection and Registration.

## Acceptance criteria

- [x] acred fill, the MCP server, and the popup put the username into the one marked input, signing in and with --only username,new-password, though an unmarked email input stands between it and the password
  Evidence: ran c074129d08a1: python3 /tmp/acred91r2.3FcT7k/check.py 1
- [x] Every form outside that rule is filled as before: with no mark or several, without a form element, with a sign-in and a sign-up part in one form, or with the mark on an input that cannot take a username
  Evidence: ran c074129d08a1: python3 /tmp/acred91r2.3FcT7k/check.py 2

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c074129d08a1: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c074129d08a1: bash -c 'git diff --exit-code --diff-filter=MDR main...HEAD -- "*_test.go" && ! git diff main...HEAD -- "*_test.go" | grep -E "^\+.*\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed ea3cc29a1fa8: Read docs/design.md Detection and Registration against page.js siteUsername, usernameFor, registers, and marked: same conditions. Searched README.md and CLI/MCP help for username: nothing describes where detection puts it.
