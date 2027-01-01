---
id: ACRED-100
title: Keep a page's words out of acred's errors
status: todo
type: bug
priority: low
labels: [security]
blocked_by: [ACRED-83]
created: 2027-01-01T00:39:59Z
updated: 2027-01-01T00:39:59Z
---

An error that a script of the page throws reaches the message of acred, so a hostile page can put words in front of an agent.

### Found so far
- Seen by the verifier of ACRED-83, with a passkey fill: a page that overwrites what the passkey script uses makes it throw, and the fill fails with `page script: Uncaught Error: ...` and the text of the page. That script runs in the world of the page. Registering has the same.
- `page.js` runs in an isolated world, which the page cannot reach. Check whether any of its errors, or one from CDP or the extension, can still carry text of the page.

### Requirements
- No message, detail, or log of acred holds text that a page chose, over CDP or through the extension. A script that failed is said in words of acred. The origin and the descriptions in `details.found` stay, as `docs/design.md` has them.
- If the thrown text is worth having for a bug report, say so and how a person can get it, without an agent being given it.

## Acceptance criteria

- [ ] A page that makes a script of acred throw gets none of its text into an error, over the CLI, MCP, and the extension

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
