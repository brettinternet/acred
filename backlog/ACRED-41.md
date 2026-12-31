---
id: ACRED-41
title: Write the extension in TypeScript, built with Bun
status: done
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
updated: 2026-12-31T22:16:56Z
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
  Evidence: ran c8f24ad0a99f: mise exec task go bun -- sh -c 'set -e; task extension:build; fresh=$(mktemp -d); sh scripts/build-extension.sh "$fresh"; diff -r bin/extension "$fresh"; grep -q "// extension/host.ts" bin/extension/worker.js; set -e; log=$(mktemp); go test -tags browser -count=1 -v -run "^TestExtensionWithoutCDP$" ./internal/e2e/ >"$log" 2>&1 || { cat "$log"; exit 1; }; grep -q -- "^--- PASS: TestExtensionWithoutCDP " "$log"; ! grep -- "--- SKIP" "$log"; grep -E -- "--- (PASS|FAIL)|^ok" "$log"'
- [x] task check fails on a type error in the extension or in internal/fill/page.js, and CI runs it
  Evidence: ran c8f24ad0a99f: mise exec task go bun -- sh -c 'set -eu; d=$(mktemp -d); d=$(realpath "$d"); git clone -q . "$d/c"; export MISE_TRUSTED_CONFIG_PATHS="$d"; check() { task -d "$d/c" check >"$d/out" 2>&1; }; check || { cat "$d/out"; exit 1; }; echo "clean clone: task check passes"; reject() { printf "%s\n" "" "$3" >>"$d/c/$1"; if check; then echo "not rejected: $1"; exit 1; fi; grep "error.*$2" "$d/out" || { cat "$d/out"; exit 1; }; git -C "$d/c" checkout -q "$1"; }; reject extension/origins.ts TS2322 '\''export const probe: number = "x";'\''; reject extension/popup.ts TS7006 '\''export const loose = (x) => x;'\''; reject internal/fill/page.js TS2322 '\''/** @type {number} */ const probe = "x";'\''; grep -n "run: task ci" .github/workflows/ci.yaml; sed -n '\''/^  ci:/,/^  [a-z]*:$/p'\'' Taskfile.dist.yaml | grep '\''task: check$'\'''
- [x] page.js in bin/extension is byte for byte internal/fill/page.js
  Evidence: ran c8f24ad0a99f: mise exec task go bun -- sh -c 'set -e; task extension:build; cmp bin/extension/page.js internal/fill/page.js'
- [x] After an unexpected failure in a fill, save, or removal, the open page shows an error and the next fill works without restarting the worker
  Evidence: ran c8f24ad0a99f: mise exec task go bun -- sh -c 'set -e; log=$(mktemp); go test -tags browser -count=1 -v -run "^TestUnexpectedFailure$" ./internal/e2e/ >"$log" 2>&1 || { cat "$log"; exit 1; }; grep -q -- "^--- PASS: TestUnexpectedFailure " "$log"; ! grep -- "--- SKIP" "$log"; grep -E -- "--- (PASS|FAIL)|^ok" "$log"'
- [x] An open popup shows a fill, save, or removal as it runs and ends without polling, and only pages of the extension can open the port that carries it
  Evidence: ran c8f24ad0a99f: mise exec task go bun -- sh -c 'set -e; log=$(mktemp); go test -tags browser -count=1 -v -run "^(TestPersonFillsFromThePopup|TestPersonChangesAccounts|TestChangeOutlivesItsPopup|TestContentScriptAsksNothing)$" ./internal/e2e/ >"$log" 2>&1 || { cat "$log"; exit 1; }; grep -q -- "^--- PASS: TestPersonFillsFromThePopup " "$log"; grep -q -- "^--- PASS: TestPersonChangesAccounts " "$log"; grep -q -- "^--- PASS: TestChangeOutlivesItsPopup " "$log"; grep -q -- "^--- PASS: TestContentScriptAsksNothing " "$log"; ! grep -- "--- SKIP" "$log"; ! grep -nE '\''setTimeout|setInterval'\'' extension/popup.ts extension/form.ts extension/options.ts; grep -E -- "--- (PASS|FAIL)|^ok" "$log"'
- [x] The browser tests, including those of the extension in Chromium, pass against the built extension without using names inside the bundle
  Evidence: ran c8f24ad0a99f: mise exec task go bun -- sh -c 'set -e; task test:browser; log=$(mktemp); go test -tags browser -count=1 -v ./internal/fill/ ./internal/e2e/ >"$log" 2>&1 || { cat "$log"; exit 1; }; echo "skipped:"; grep -- "--- SKIP" "$log" || echo none; for name in TestExtensionWithoutCDP TestPersonFillsFromThePopup TestUnexpectedFailure; do grep -q -- "^--- PASS: $name " "$log"; done'
- [x] docs/development.md describes the extension sources, build, and type check
  Evidence: ran c8f24ad0a99f: sh -c 'set -e; for word in '\''^## Extension'\'' '\''scripts/build-extension.sh'\'' '\''task extension:check'\'' '\''strict TypeScript'\'' '\''messages.ts'\'' '\''worker.ts'\'' '\''host.ts'\'' '\''realms.ts'\'' '\''person.ts'\'' '\''origins.ts'\''; do grep -q -- "$word" docs/development.md; done'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c8f24ad0a99f: mise exec task -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: claimed c8f24ad0a99f: Verify: PASS @ 47f94cb by an independent verifier, by reading; rebased since over a backlog-only commit, and every recorded command re-run
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed c8f24ad0a99f: Verify: PASS @ 47f94cb by an independent verifier, by reading; rebased since over a backlog-only commit, and every recorded command re-run
