---
id: ACRED-47
title: View, edit, and use accounts in the extension
status: todo
type: feature
priority: medium
labels: [extension, security]
refs: [docs/extension-accounts.md]
files: [extension/, internal/cli/, internal/vault/, internal/confirm/, docs/]
created: 2026-12-31T17:33:18Z
updated: 2026-12-31T18:42:44Z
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

- [ ] Every child is done, and docs/extension-accounts.md is gone, with what it says in docs/design.md and docs/extension-ui.md as a description of what exists
- [ ] docs/extension-ui.png shows the account view and the form as they are built
- [ ] Human: with the signed bundle and bin/extension loaded unpacked in Chrome on macOS, open an account from the popup. (1) Change only its password and approve with Touch ID; it still has its TOTP and fields. (2) Add a site and read the question, which must name that site. (3) Show the password, which must appear after Touch ID. (4) Copy it, paste it elsewhere, and see that it is gone from the clipboard after 45 seconds
- [ ] Human: ACRED-67. With the signed bundle in Chrome on macOS and extension.fill: confirm, sign in from the popup, approving once and declining once

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
