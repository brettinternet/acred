---
id: ACRED-122
title: Say that the connection was lost, not that the page changed
status: in-progress
type: bug
priority: medium
created: 2027-01-01T04:27:03Z
updated: 2027-01-01T05:23:40Z
---

When the connection to the debugging port is lost during a fill, acred says `navigated`, that the page changed, and to try again. The password may still be in the page, and nothing says so.

### Found so far
- By the verifier of ACRED-98, by trying it over CDP. Over the extension, and in the popup, the message says that the values may still be in the page.
- ACRED-98 added `fill.ErrLost` for a connection that is lost, which the extension uses, and `leaves` in `internal/fill/fill.go` adds what is left in the page. `realmErr` in `internal/cdp` maps a closed connection to `ErrGone`.

### Requirements
- A lost connection is told apart from a page that was left or a tab that was closed, which stay `navigated`.
- The message does not say to try again without saying what may be in the page.

## Acceptance criteria

- [ ] A fill over CDP whose connection is lost says so, and whether the values may still be in the page
- [ ] A page that navigates and a tab that is closed are still reported as navigated

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
