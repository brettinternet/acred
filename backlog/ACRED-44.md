---
id: ACRED-44
title: Fill from the terminal UI
status: in-progress
type: feature
priority: high
labels: [cli, security]
parent: ACRED-42
blocked_by: [ACRED-43, ACRED-68]
refs: [docs/tui.md]
files: [internal/tui/, internal/cli/tui.go, docs/design.md]
created: 2026-12-31T16:47:19Z
updated: 2026-12-31T22:16:17Z
---

Sign in from the terminal UI: `enter` fills the selected account, and `F` fills with options.

### Intent
Filling is what the TUI is for. Design: `docs/tui.md`, section Filling. The parent item holds the shared decisions and where the sibling projects are.

### Found so far
- `operations.fill` in `internal/cli/operations.go` with `deps.bound(binding)` is the whole operation, as `runFill` in `internal/cli/fill.go` calls it. Call it with the terminal UI's grant from ACRED-43, marked as a person's in the way ACRED-68 built, and not with `terminalGrant`, which is an agent's. Nothing in `internal/fill` needs to change.
- **Quitting can leave a password in the page.** When its context is cancelled, `Filler.Fill` clears the secret fields in a deferred call that outlives the context. Bubble Tea does not wait for running commands when it quits, and the process would exit under that call. So the adapter counts its running operations, and `acred` cancels them and waits for them after `program.Run` returns, however it returned. Each browser call is already bounded at 5 seconds.
- `ambiguous_tab` has the tabs in `Details["candidates"]` as `[]fill.Page`, redacted. Retry with `Options.TargetID`.
- `Options.Submit` nil means the default: a sign-in submits, and a fill of `Only` does not. Keep it nil until the person changes it.
- `fill.ParseOnly` checks field names, `new-password` included. It refuses `password` with `new-password`, so the options must not offer both at once.
- A wait for a one-time code can take 40 seconds, and `internal/fill` reports no progress. Show the time that has passed, not a guess at the reason.

```go
// In the adapter. Every operation runs through it.
func (c *client) run(ctx context.Context) (context.Context, func()) {
	c.running.Add(1) // sync.WaitGroup
	ctx, cancel := context.WithCancel(ctx)
	return ctx, func() { cancel(); c.running.Done() }
}

// In the command, after the terminal is restored.
_, err := program.Run()
cancel()
client.running.Wait()
```

### Borrow
- The spinner and its tick, which runs only while something is active: noon `internal/tui/tui.go` 219-300 (`animateMsg`, `startAnimation`, `hasActivity`) and `view.go` 17 and 1155.
- The menu of tabs: the row window and selection of `launcherLayout` in backlog `internal/tui/overlay.go` 63-95, drawn with this package's spans. Draw it in place of the lines of detail, or over the bottom of the list. No centered panel is needed.
- The question in the status row: noon `internal/tui/tui.go` 321-331 and `view.go` 1007-1053.

### Requirements
- As `docs/tui.md` says. One fill at a time; `enter` during one does nothing.
- Success and failure use the words of the CLI, and a failure shows its code.
- `enter` is a person's fill, so what ACRED-68 leaves to the person in the popup is left here too. The status line then says that the fields were filled and that the person submits.
- Tabs are read again after a fill.
- When the design's section on Clients in `docs/design.md` names the clients and their operations, include the TUI under the terminal, as implemented.

### Out of scope
Progress from inside a fill, filling several accounts, choosing another browser while running.

## Acceptance criteria

- [x] Enter signs in to the test application in both of its steps, with the results and failure codes of acred fill
  Evidence: ran 7692037777b8: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium sh -c 'mise exec go bun -- go test -tags browser -count=1 ./internal/e2e/ -run '\''^TestTUIFills$/two_steps'\'' && mise exec go -- go test -count=1 ./internal/tui/ -run '\''^TestFillAsksForWhatWasChosen$'\''' # Re-run by the verifier at 7692037
- [x] When several tabs fit, they are offered with redacted URLs and the chosen one is filled
  Evidence: ran 7692037777b8: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium sh -c 'mise exec go bun -- go test -tags browser -count=1 ./internal/e2e/ -run '\''^TestTUIFills$/two_tabs'\'' && mise exec go -- go test -count=1 ./internal/tui/ -run '\''^TestFillAsksForWhatWasChosen$'\''' # Re-run by the verifier at 7692037
- [x] F fills chosen fields, new-password included, and submits by the rules of acred fill unless told otherwise
  Evidence: ran 7692037777b8: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium sh -c 'mise exec go bun -- go test -tags browser -count=1 ./internal/e2e/ -run '\''^TestTUIFills$/new_password'\'' && mise exec go -- go test -count=1 ./internal/tui/ -run '\''^TestFillAsksForWhatWasChosen$'\'' && mise exec go -- go test -tags browser -count=1 ./internal/fill/ -run '\''^TestPersonUsername$'\'' && mise exec go -- go test -count=1 ./internal/cli/ -run '\''^TestTUIFillsOnlyWhatWasListed$'\''' # Re-run by the verifier at 7692037
- [x] Quitting, SIGHUP, or esc while a filled password is still in the page clears it before the process ends
  Evidence: ran 7692037777b8: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium sh -c 'mise exec go -- go test -count=1 -run '\''^(TestTUIClearsAFillBeforeItEnds|TestHangup)$'\'' ./internal/cli/ ./cmd/acred/'

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 7692037777b8: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium sh -c 'mise exec -- task ci && mise exec -- task test:browser' # Re-run by the verifier at 7692037
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 7692037777b8: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium sh -c '! git diff main...HEAD -- "*_test.go" | grep -E "^-func Test|^\+.*t\.Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 7692037777b8: Read at 7692037: README line, docs/tui.md intro and Filling, docs/design.md Clients table, Terminal UI, Detection retry, Filling as a person, and acred tui help describe filling as implemented; opening, copying and editing stay marked proposed
