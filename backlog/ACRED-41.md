---
id: ACRED-41
title: Write the extension in TypeScript, built with Bun
status: todo
type: feature
priority: medium
labels: [extension]
blocked_by: [ACRED-40, ACRED-52, ACRED-68]
files:
  - extension/
  - internal/chrometest/
  - internal/e2e/
  - Taskfile.dist.yaml
  - docs/development.md
created: 2026-12-31T16:32:52Z
updated: 2026-12-31T18:42:41Z
---

Write the extension in strict TypeScript, bundled with Bun, and fix the weak spots that typing its messages exposes. What a person sees does not change.

### Intent
The extension handles secrets and speaks an untyped message protocol, and nothing checks its JavaScript beyond formatting. This comes after ACRED-40, which rewrites the same files, and before ACRED-38, so that the store package and its tests use the final build. It also comes after ACRED-52 and ACRED-68, which change a little of the JavaScript, and before every other item that changes `extension/`, so that those are written once.

### Found so far
These describe the code before ACRED-40, ACRED-52, and ACRED-68. Check each against what they leave.
- A trial `tsc` run with `chrome-types` found no outright bug. In strict mode it flagged realm entries and `filling` in `worker.js`, which gain properties after they are created, and message payloads that are implicitly `any`.
- `internal/fill/page.js` is embedded by Go, and a fill requires the extension's copy to have the same SHA-256. Generated output could change with a Bun upgrade and break fills between releases. The file passes `checkJs` in non-strict mode as it is.
- In `worker.js`, a `fill()` that throws partway leaves `filling` set, so later fills are ignored and the popup polls without end. The message handler can also fail without answering.
- The popup asks for the state every 200 ms, and reading an outcome clears it. A message of `{}` asks for the state, and one of `{name}` renames.
- The check for a web address and the making of a match pattern are repeated in the worker, the popup, and the account page.
- `internal/chrometest/extension.go` copies `extension/*` rather than the output of `task extension:build`. Browser tests also call globals of the worker, such as `ask`, `settled`, `drop`, `host`, and `filling`.

### Requirements
- Extension sources are TypeScript in strict mode. `bun build` bundles them, unminified, into `bin/extension`. `typescript` and `chrome-types` are pinned development dependencies with a lockfile; nothing is added at run time, and no UI or extension framework.
- `internal/fill/page.js` stays JavaScript, is shipped byte for byte, and is type-checked with `checkJs`.
- `task check`, and so CI, type-checks the extension and the page script.
- One discriminated union describes the messages between the extension's pages and the worker, with an explicit operation for each. The messages of the native host are typed to match `internal/extension/protocol.go`.
- A fill, save, or removal that fails unexpectedly ends with an error that is shown, and leaves the worker able to start another. Every message from the extension's pages is answered.
- The worker pushes its state to an open page over a port instead of being polled. It accepts such a port only from the extension's own pages, and a content script's port stays bound to its realm.
- The origin helpers have one implementation, and the worker is split by concern: the host connection, realms, and what the person started.
- The browser tests run the built extension, and do not depend on names inside the bundle.

### Out of scope
Styles and wording, changes to the native host protocol or the page script's behavior, the store package (ACRED-38), and Firefox or Safari.

## Acceptance criteria

- [ ] task extension:build bundles the TypeScript sources with Bun, unminified, into bin/extension, and the result loads unpacked
- [ ] task check fails on a type error in the extension or in internal/fill/page.js, and CI runs it
- [ ] page.js in bin/extension is byte for byte internal/fill/page.js
- [ ] After an unexpected failure in a fill, save, or removal, the open page shows an error and the next fill works without restarting the worker
- [ ] An open popup shows a fill, save, or removal as it runs and ends without polling, and only pages of the extension can open the port that carries it
- [ ] The browser tests, including those of the extension in Chromium, pass against the built extension without using names inside the bundle
- [ ] docs/development.md describes the extension sources, build, and type check

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
