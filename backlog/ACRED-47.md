---
id: ACRED-47
title: View, edit, and use accounts in the extension
status: done
type: feature
priority: medium
labels: [extension, security]
refs: [docs/extension-accounts.md]
files: [extension/, internal/cli/, internal/vault/, internal/confirm/, docs/]
created: 2026-12-31T17:33:18Z
updated: 2027-01-02T04:14:38Z
---

Let a person look at, edit, and use a stored account in the popup, the way other password managers do. Designed in `docs/extension-accounts.md`, with a picture of every state in `docs/extension-accounts.png`. Read that document first: it settles the views, the wording, the messages, and what changes in the contract.

This item holds what its children share. Work on the children, in the order their blockers give.

### Intent
`⋯` opens a form that says "Replace" and is empty but for the sites. To change a password a person enters the TOTP secret again too, and nothing stored can be seen or copied. People know how a password manager works, and this does not work like one. Replacing also drops named fields and commands that the form never mentions.

### Shared decisions
- The person is asked for a fingerprint, not for more typing. What a change or a reveal takes is decided in the native host and the configuration file, never in the extension.
- An edit is still a save of the whole account. Values the form does not hold are kept by name, and the host fills them in from the store.
- The seed of a TOTP secret never leaves acred, and MCP gets nothing new.
- `view`, `reveal`, the clipboard, and the save that keeps values are built for the terminal UI first, by ACRED-45 and ACRED-46. The children here use them and add what is the extension's.
- `docs/extension-ui.md` rules the rest: its tokens, the two lines kept for a message, one filled button in a view, and a visible label on every input.
- As each child is built, move its part of `docs/extension-accounts.md` into `docs/design.md` and `docs/extension-ui.md`. Where the design proves wrong in a real browser, change the document in the same commit and say why.
- Change the messages to what is best now, not to what an earlier extension sends. Raise `protocolVersion` in `internal/extension/protocol.go` with its copy in the extension, so that halves that do not match are refused and no field is lost.

### Tests
Implement first. Some tests assert what this design replaces, and each child names them. Change those to the new behavior and keep what they guard: nothing changes without the approval, no secret is in a message, an address, or what the worker keeps, and no form submits by the browser itself.

## Acceptance criteria

- [x] Every child is done, and docs/extension-accounts.md is gone, with what it says in docs/design.md and docs/extension-ui.md as a description of what exists
  Evidence: ran cefde7a0736c: sh -c '! grep -L "^status: done" $(grep -lE "^parent: ACRED-47$" backlog/*.md) | grep . && test ! -e docs/extension-accounts.md && ! git grep -q extension-accounts.md -- docs README.md' # what it said is in docs/extension-ui.md and docs/design.md, compared section by section
- [x] docs/extension-ui.png shows the account view and the form as they are built
  Evidence: ran cefde7a0736c: sh -c 'CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec -- task docs:popup && git diff --exit-code -- docs/*.png' # recorded again from the built extension: the same bytes

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran cefde7a0736c: mise exec -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran cefde7a0736c: sh -c 'git diff --exit-code 76a9bfd cefde7a -- '\''*_test.go'\'' extension internal' # what this ticket itself changed is docs; each child records its own
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran cefde7a0736c: sh -c 'mise exec -- task check:format && mise exec -- go test -count=1 -run '\''ReadmeConfigurations'\'' ./internal/e2e/' # docs/design.md, docs/extension-ui.md, docs/tui.md and README read against each other
