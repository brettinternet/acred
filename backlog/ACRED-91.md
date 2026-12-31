---
id: ACRED-91
title: Prefer the input that the site marks for the username
status: todo
type: bug
priority: medium
labels: [cdp, extension]
parent: ACRED-51
blocked_by: [ACRED-68]
created: 2026-12-31T21:29:24Z
updated: 2026-12-31T21:29:24Z
---

With one input marked `autocomplete="username"` in the form, the username can still go into another one, which stands closer to the password.

### Found so far
Seen by the verifier of ACRED-68, in round 4:
- `<input autocomplete="username"><input type="email" name="invite[email]">` and two new passwords: `--only username,new-password`, by the CLI or over MCP, fills `invite[email]` and leaves the marked input empty. This is older than ACRED-68, but the refusal of a new password now recommends that very call in `details.retry`. With `--submit` the form is then sent like that.
- Signing in does the same with an invite input next to the password.
- A person's fill of a form that sets or changes a password has it right: `ownUsername` in `internal/fill/page.js`. The general search is `before.findLast(isUsername)` and `before.at(-1)` there.

### Requirements
- If exactly one input of the password's form that a person can see is marked `autocomplete="username"`, it is the username input, for every client, when signing in and with `--only`.
- With no such mark, or with several, everything stays as it is.
- `docs/design.md` says so under Detection and Registration.

## Acceptance criteria

- [ ] acred fill, the MCP server, and the popup put the username into the one marked input, signing in and with --only username,new-password, though an unmarked email input stands between it and the password
- [ ] Forms with no marked input, or with several, are filled as before

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
