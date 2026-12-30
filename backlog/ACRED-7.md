---
id: ACRED-7
title: Implement browser profile resolution and minimal CDP client
status: done
type: feature
priority: high
labels: [cdp, security]
milestone: m1
blocked_by: [ACRED-1]
refs: [docs/design.md]
files: [internal/cdp/, go.mod, go.sum, internal/fill/]
created: 2026-12-30T19:32:56Z
updated: 2026-12-30T20:25:16Z
---

Define the `Browser`/`Realm` seam in `internal/fill`, then implement browser profile resolution and the hand-written CDP client implementing `fill.Browser` and `fill.Realm` in `internal/cdp`.

### Design reference
See `docs/design.md` sections **Browser binding**, **Workspaces and shared sessions**, **Tab selection**, **Transport**, **Implementation**, and **Verified**.

### Requirements

#### 0. Transport seam (`internal/fill`)
Define the interfaces from `docs/design.md` here, so the page script in ACRED-6 can be tested in a real browser from the start:
```go
type Page struct {
    ID    string `json:"id"`
    URL   string `json:"url"`
    Title string `json:"title"`
}

type Browser interface {
    Pages(ctx context.Context) ([]Page, error)
    Open(ctx context.Context, pageID string) (Realm, error)
}

type Realm interface {
    Call(ctx context.Context, function string, args ...any) (json.RawMessage, error)
    Close() error
}
```
Define `var ErrGone = errors.New("realm gone")`, returned by `Realm.Call` once the document has been replaced or the tab closed.

#### 1. Browser profile binding (M1: profile directory + default)
Resolve the browser profile directory without ever scanning ports or falling back to another browser:
1. Explicit `UserDataDir` option (from `--user-data-dir` or `ACRED_USER_DATA_DIR`), resolved relative to working directory.
2. Default `.acred/profile` under the working directory.
   - When using the default profile directory, ensure `.acred/.gitignore` exists (creating `.acred/` if needed and writing `*`, which also ignores the file itself) so live session cookies cannot be committed. Do NOT write `.gitignore` into arbitrary user-specified `--user-data-dir` paths.
- Expose the `.gitignore` step separately from connecting, so `acred mcp` can run it at startup.

#### 2. `DevToolsActivePort` parsing and loopback WebSocket dialing
- Read `<profileDir>/DevToolsActivePort`:
  - Line 1: decimal TCP port (1–65535).
  - Line 2: WebSocket path containing Chrome's per-launch GUID (e.g. `/devtools/browser/<guid>`).
- Dial `ws://127.0.0.1:<port><path>` directly over a pure-Go WebSocket library (`github.com/coder/websocket`, `CGO_ENABLED=0`). Raise its read limit with `SetReadLimit`: the default closes the connection on any message over 32 KiB, which a target list can exceed.
- Missing/malformed `DevToolsActivePort` or rejected WebSocket handshake (e.g., stale file with wrong GUID from an exited browser) returns `*acrederr.Error` with code `browser_unavailable` and actionable guidance.

#### 3. Minimal hand-written CDP client (`fill.Browser` and `fill.Realm`)
Keep it small (~12 CDP methods) and NEVER log CDP protocol traffic (which carries secrets):
- JSON-RPC message multiplexer over a single browser WebSocket connection correlating request `id` and flattened `sessionId`, respecting `ctx.Done()`.
- `Pages(ctx)`: invoke `Target.getTargets`, filter to top-level `type == "page"` targets (skipping `subtype: "prerender"`), returning `[]fill.Page` (`ID`, `URL`, `Title`).
- `Open(ctx, targetID)`:
  - Accept EITHER a **page target ID** OR a **tab target ID** (needed for Chrome DevTools MCP `get_tab_id` and Playwright MCP CDP session targets):
    - Query `Target.getTargets` with `filter: [{}]`, because the default filter omits tab targets; if `targetID` is a `tab` target, attach to the tab target (`Target.attachToTarget`) / query its child targets (`Target.getTargets` / `Target.setAutoAttach`) to resolve its active `page` target ID.
  - Attach to the page target via `Target.attachToTarget` with `flatten: true` to get a `sessionId`.
  - Get main frame ID via `Page.getFrameTree`.
  - Create private isolated world via `Page.createIsolatedWorld` (`frameId`, `worldName: "acred"`, `grantUniveralAccess: false`) → `executionContextId`.
  - Obtain a remote object handle for `globalThis` in that isolated world (`Runtime.evaluate` with `expression: "globalThis"`, `contextId: executionContextId`, `returnByValue: false`). Use the numeric `executionContextId` only for this one call. Chrome reuses the number across processes: after a navigation to another site, a call by number was observed to run in the new document. The object handle fails instead.
- `Realm.Call(ctx, function, args...)`:
  - Call `Runtime.callFunctionOn` with `objectId: globalObjectID`, `functionDeclaration: function`, `arguments` marshaled as `CallArgument{Value: arg}`, `returnByValue: true`, `awaitPromise: true`.
  - Map these to `fill.ErrGone`: `Cannot find context with specified id`, `Inspected target navigated or closed` (a call in flight during navigation), `Execution context was destroyed`, and `Session with given id not found`.
  - When a tab closes, Chrome never answers the calls in flight. On `Target.detachedFromTarget`, fail that session's pending calls with `fill.ErrGone`; when the socket closes, fail all pending calls.
  - Surface JS `exceptionDetails` as clean errors without dumping secret arguments.
- `Realm.Close()`: detach session via `Target.detachFromTarget` (best-effort with short timeout).
- `Client.Close()`: close WebSocket cleanly.

### Verification
- Unit tests with an in-process `httptest` WebSocket mock CDP server covering:
  - `DevToolsActivePort` parsing, missing file, malformed port, and rejected handshake (stale GUID) → `browser_unavailable`.
  - Default `.acred/profile` creates `.acred/.gitignore`; custom `--user-data-dir` does not.
  - `Pages()` filtering of `type == "page"` targets.
  - `Open()` with both a page target ID and a tab target ID.
  - `Realm.Call()` argument passing, return JSON decoding, each error above → `fill.ErrGone`, and a pending call released by `Target.detachedFromTarget`.
  - A message larger than 32 KiB.
- Run `task race` and `task ci`.

## Acceptance criteria

- [x] Resolver binds --user-data-dir / ACRED_USER_DATA_DIR or default .acred/profile without scanning ports or falling back, writing .acred/.gitignore when using the default profile
  Evidence: ran c78ae140a6d6: mise exec go -- go test -race -count=1 -run 'TestProfileGitignore|TestConnectUnavailable' ./internal/cdp/
- [x] DevToolsActivePort parser reads port and GUID WebSocket path, dialing loopback directly and mapping missing files or rejected GUID handshakes to acrederr browser_unavailable
  Evidence: ran c78ae140a6d6: mise exec go -- go test -count=1 -run 'TestConnectUnavailable|TestReadActivePort|TestPages|TestLargeMessage' ./internal/cdp/
- [x] CDP client implements fill.Browser and fill.Realm with CGO_ENABLED=0 and never logs protocol payloads
  Evidence: ran c78ae140a6d6: sh -c 'CGO_ENABLED=0 mise exec go -- go build ./... && mise exec go -- go vet ./internal/cdp ./internal/fill && ! grep -nE "\blog\.|fmt\.(F)?Print|slog\.|os\.Std(err|out)" internal/cdp/client.go internal/cdp/profile.go'
- [x] Open resolves both page target IDs and tab target IDs, creates a main-frame isolated world, and executes Realm.Call via Runtime.callFunctionOn on an object handle, never a numeric context ID
  Evidence: ran c78ae140a6d6: mise exec go -- go test -race -count=1 -run TestOpen ./internal/cdp/
- [x] Navigation, context-destroyed, and session-gone errors map to fill.ErrGone, and closing the tab releases calls in flight with fill.ErrGone
  Evidence: ran c78ae140a6d6: mise exec go -- go test -race -count=1 -run 'TestCallGone|TestCallReleasedByDetach|TestCallReleasedBySocketClose|TestCallContextCancel' ./internal/cdp/
- [x] Mock WebSocket CDP tests pass under task race and task ci
  Evidence: ran c78ae140a6d6: mise exec -- task ci
- [x] internal/fill defines Browser, Page, Realm, and ErrGone matching docs/design.md
  Evidence: ran c78ae140a6d6: sh -c 'mise exec go -- go vet ./internal/fill && grep -q "type Browser interface" internal/fill/browser.go && grep -q "type Realm interface" internal/fill/browser.go && grep -q "type Page struct" internal/fill/browser.go && grep -q "ErrGone = errors.New(\"realm gone\")" internal/fill/browser.go'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran c78ae140a6d6: sh -c 'mise exec -- task ci && git diff --quiet HEAD'
- [x] No test was deleted, skipped, or weakened
  Evidence: ran c78ae140a6d6: sh -c 'test -z "$(git diff --diff-filter=DM --name-only main...HEAD -- "*_test.go")" && ! git diff main...HEAD | grep -E "^\+.*t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: ran 6bbf81322bbf: sh -c 'test -z "$(git diff --name-only ba58bd3..6bbf813 -- README.md docs/ cmd/ internal/cli/)"' # No README/docs/help changes on landed commit 6bbf813; internal/fill/browser.go matches docs/design.md Transport interfaces verbatim.
