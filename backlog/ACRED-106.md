---
id: ACRED-106
title: Say exactly when a page that blocks keeps what was filled
status: done
type: docs
priority: low
created: 2027-01-01T01:13:01Z
updated: 2027-01-02T03:37:40Z
---

Small inaccuracies that the third verification of ACRED-92 at e81e7af found in the documents and the help.

### Found so far
- `docs/design.md`, terminal UI: "has ended and cleared what it wrote" says too much when a dialog blocks the page. Cleanup, which it links to, says that such a page may keep the values.
- `docs/design.md`, the paragraph on dialogs: "first tries to clear" leaves out the exception that Cleanup gives, of a page that submitted by itself.
- The help of the CLI: "values stay in the page" holds only for a fill that ends without an error.
- To look into, the same before ACRED-92: in a probe, a fill by a person of `username` and `new-password`, without submit, on a sign-up form was refused with "no username field". Find out whether the form or acred was wrong, and file a task of its own if it is acred.

## Acceptance criteria

- [x] docs/design.md and the help say the same as Cleanup about when values stay in the page
  Evidence: ran bef47473b992: sh -c '! rg -n "cleared what it wrote|first tries to|values stay in the page" docs/design.md internal/cli && mise exec -- go run ./cmd/acred fill --help | rg "A fill that succeeds without"' # Read every sentence on values staying or cleared against Cleanup, fill.go and page.js; one reviewer pass, both findings fixed. Command: old wordings gone, help carries the new sentence.
- [x] The refusal "no username field" on a sign-up form is explained in the handoff, or filed
  Evidence: ran c7723d2804b9: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -overlay /tmp/acred-audit/EpHI3c/overlay.json -tags browser -count=1 -run '^TestZZProbeNoUsername$' ./internal/fill/ # Implementer handoff (session sup-01a2cd58-acred-106) read; the probe asserts every behavior it claims, in Chromium over CDP

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c7723d2804b9: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c7723d2804b9: git diff --quiet 'da1707f^1' da1707f -- '*_test.go'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran bef47473b992: mise exec -- task check:format # Help, MCP description and design.md edits describe current fill.go/page.js behavior; no behavior or contract changed. README and tui.md needed no change.
