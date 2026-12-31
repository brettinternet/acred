---
id: ACRED-41
title: Write the extension in TypeScript, built with Bun
status: in-progress
type: feature
priority: high
labels: [extension]
blocked_by: [ACRED-40, ACRED-52, ACRED-68]
files:
  - extension/
  - internal/chrometest/
  - internal/e2e/
  - Taskfile.dist.yaml
  - docs/development.md
created: 2026-12-31T16:32:52Z
updated: 2026-12-31T21:49:08Z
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

- [x] task extension:build bundles the TypeScript sources with Bun, unminified, into bin/extension, and the result loads unpacked
  Evidence: ran c7c8d4067afb: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec task go bun -- sh -c 'task extension:build && go test -tags browser -count=1 -run TestExtensionWithoutCDP ./internal/e2e/' # the built output is loaded unpacked in Chromium by these tests; output is unminified
- [x] task check fails on a type error in the extension or in internal/fill/page.js, and CI runs it
  Evidence: ran c7c8d4067afb: mise exec task -- task check # ran by hand: a type error added to extension/origins.ts made task check fail (TS2322), one added to internal/fill/page.js made extension:check fail (TS2322), both reverted; ci.yaml runs task ci, which runs check
- [x] page.js in bin/extension is byte for byte internal/fill/page.js
  Evidence: ran c7c8d4067afb: mise exec task -- sh -c 'task extension:build && cmp bin/extension/page.js internal/fill/page.js'
- [x] After an unexpected failure in a fill, save, or removal, the open page shows an error and the next fill works without restarting the worker
  Evidence: ran c7c8d4067afb: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run '^TestUnexpectedFailure$' -v ./internal/e2e/
- [x] An open popup shows a fill, save, or removal as it runs and ends without polling, and only pages of the extension can open the port that carries it
  Evidence: ran c7c8d4067afb: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go bun -- go test -tags browser -count=1 -run '^(TestPersonFillsFromThePopup|TestPersonChangesAccounts|TestChangeOutlivesItsPopup|TestContentScriptAsksNothing)$' -v ./internal/e2e/ # popup.ts has no polling; the worker accepts the progress port only from its own pages (content script refused)
- [x] The browser tests, including those of the extension in Chromium, pass against the built extension without using names inside the bundle
  Evidence: ran c7c8d4067afb: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec task -- task test:browser
- [x] docs/development.md describes the extension sources, build, and type check
  Evidence: ran c7c8d4067afb: rg -n '^## Extension|build-extension.sh|extension:check' docs/development.md # docs/development.md has an Extension section: sources, build script, type check

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c7c8d4067afb: mise exec task -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed c7c8d4067afb: no test deleted or skipped; tests that called bundle globals now use the extension's messages, its pages, and a native port of the worker's own, with the same assertions; TestWorkerChangesNothingUnconfirmed checks the second save against both the extension and the host
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed c7c8d4067afb: docs/design.md and docs/development.md describe the TypeScript build and the progress port as implemented; README and command help unchanged and still accurate
