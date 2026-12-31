---
id: ACRED-43
title: Show accounts, open tabs, and status in a terminal UI
status: done
type: feature
priority: high
labels: [cli]
parent: ACRED-42
blocked_by: [ACRED-52]
refs: [docs/tui.md]
files:
  - internal/tui/
  - internal/cli/tui.go
  - internal/cli/root.go
  - internal/cli/config.go
  - internal/cli/doctor.go
  - internal/cli/operations.go
  - go.mod
created: 2026-12-31T16:47:19Z
updated: 2026-12-31T21:16:01Z
---

Open a terminal UI that shows the accounts, which of them fit an open tab, and what `doctor` finds. Nothing is changed or filled yet.

### Intent
This is the base the other parts build on: the program, its adapter to acred's operations, and the rendering. Design: `docs/tui.md`, sections Starting it, Accounts, Status, and Handling secrets. The parent item holds the shared decisions and where the sibling projects are.

### Found so far
- `withConfig` in `internal/cli/config.go` wraps the actions of subcommands only. The root action does not load the configuration file, so bare `acred` must, or it would ignore `store` and `browser` settings. Help, `--version`, and completion must go on without reading it.
- The root action is set in `handleUsage` in `internal/cli/root.go`, which prints help. The browser starts acred with a `chrome-extension://` argument, which `hostArgs` handles before any of this.
- `operations.list` returns `accountView`, which lacks `Username`, `SavedAt`, and `Matches`. Split it so that the adapter gets the `[]vault.AccountSummary` that it is made from, under the same grant check.
- The adapter has a grant of its own, with `list` only for now, and later items add to it. Do not use `terminalGrant`: the terminal UI is a person and `acred fill` is not (ACRED-51), and the grant is what tells them apart.
- `runDoctor` in `internal/cli/doctor.go` gathers its checks and prints them in one function. Split out the gathering. The TUI needs `name`, `status`, `code`, `message`, and `fix`.
- For tabs use `deps.ProbeBrowser` as `checkBrowser` does, with its 5-second `connectTimeout`: `OpenBrowser` writes `.acred/.gitignore`, and a poll must write nothing. Take the browser's name through `productShape`, since the text comes from whatever listens there.
- An account fits a tab when `origin.Normalize(page.URL)` succeeds and `summary.Matches` takes the result, as in `selectTab` in `internal/fill/fill.go`. ACRED-56 widens this for a person; if it is done, count by its rule. Pass URLs through `fill.RedactURL` in the adapter, so that a full URL never reaches the TUI.
- Bubble Tea 2.2.0 reads `TEA_TRACE` in `NewProgram` and then logs raw input (`tea.go` lines 688 and 1095; ultraviolet `terminal_reader.go` line 200). Passwords will be typed here. `os.Unsetenv("TEA_TRACE")` before `tea.NewProgram`.
- `cmd/acred/main.go` already turns SIGINT, SIGTERM, and SIGHUP into a cancelled context. Pass it with `tea.WithContext` and use `tea.WithoutSignalHandler`, so that there is one path. A cancelled context at the end is not an error.

### Copy from noon, `internal/tui`
| What | Where | Change |
| --- | --- | --- |
| `style`, `span`, `clipSpans`, `fitSpans`, `justify`, `truncateLeft`, palettes, `newTheme`, `mix`, `displayText` | `style.go` 14-272 | Leave out the log functions below. `displayText` must also escape Unicode category Cf, which noon does not: an account stored by an earlier build may have such an alias |
| `column`, `newTable`, `header`, `row`, `tableRows`, `emptyRow` | `view.go` 327-447 | A ranked column gives up room first: rank FIELDS above SITE, and SITE above USERNAME |
| `listLayout`, `frame` | `view.go` 120-170 | Hides the detail and gap rows in short windows |
| `helpColumns`, `helpRows`, `helpBody` | `view.go` 877-1003 | Keys of `docs/tui.md`, only those that work |
| `statusRow`, `messageSpans`, `positionItems` | `view.go` 1005-1129 | |
| `keyName`, `listMove`, `scrollOffset`, `clamp`, `flash` | `tui.go` 302, 365, 948, 1616, 580 | |
| `programResume` | `view.go` 74-118, and `internal/cli/resume.go` 22-42 | `acred tui` with the `--store` and binding flags that were given. Bubble Tea sends it only when the terminal asks |
| Color profile and background messages | `tui.go` 235-246 | |

And `lineInput` for the filter from backlog, `internal/tui/line.go`, whole (125 lines). Replace its `textutil.Line` with `displayText`.

noon's `Update` calls its store directly. **Do not copy that.** A Linux keyring can wait two minutes for a person. Every call to the adapter is a `tea.Cmd`, and an answer that is out of date is dropped:

```go
type accountsMsg struct {
	generation int
	accounts   []vault.AccountSummary
	err        error
}

func (m *Model) loadAccounts() tea.Cmd {
	m.generation++
	generation, client, ctx := m.generation, m.client, m.ctx
	return func() tea.Msg {
		accounts, err := client.Accounts(ctx)
		return accountsMsg{generation, accounts, err}
	}
}
```

The view that Bubble Tea v2 wants, from noon:

```go
view := tea.NewView(strings.Join(rows, "\n"))
view.AltScreen = true
view.ProgramResume = m.programResume() // not while quitting
```

A start for the adapter's interface. Later items extend it:

```go
// Client is acred's operations, as the person at the terminal may use them.
type Client interface {
	Accounts(ctx context.Context) ([]vault.AccountSummary, error) // no secret is read
	Tabs(ctx context.Context) (Browser, error)                    // name, and pages with redacted URLs
	Checks(ctx context.Context) []Check                           // doctor's
}
```

### Requirements
- Everything in the named sections of `docs/tui.md`, except keys of the later items.
- The store is never polled. Tabs are, every 5 seconds, one request at a time.
- The selection stays on the same alias when the list is read again.
- An error of the store or browser is shown with its code and leaves the last list visible, marked in the title.

### Out of scope
Filling, copying, changing accounts, mouse support.

## Acceptance criteria

- [x] acred with no arguments opens the TUI when stdin and stdout are terminals and prints help otherwise, and acred tui takes --store and the browser binding flags; both follow the configuration file
  Evidence: ran 95f1cd75e87c: mise exec go -- go test -count=1 -run '^TestTUIStarts$' ./internal/cli/
- [x] The list shows each account with its username, sites, fields, and the number of open tabs it fits, over CDP and through the extension
  Evidence: ran 95f1cd75e87c: sh -c 'mise exec go -- go test -count=1 -run '\''^TestListCountsTheTabsAnAccountFits$'\'' ./internal/tui/ && CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -run '\''^TestTUIShowsOpenTabs$'\'' ./internal/e2e/'
- [x] With a store call that does not return, moving, help, and quitting still work, and the store is read only at the start, on r, and after a change
  Evidence: ran 95f1cd75e87c: mise exec go -- go test -count=1 -run '^(TestStoreThatDoesNotReturn|TestStoreIsReadOnlyAtTheStartAndOnR)$' ./internal/tui/
- [x] Status shows the checks of acred doctor with their codes and fixes, and opens first when the store fails
  Evidence: ran 95f1cd75e87c: mise exec go -- go test -count=1 -run '^TestStatusOpensWhenTheStoreFailsAtTheStart$' ./internal/tui/
- [x] With TEA_TRACE set, the TUI writes no such file
  Evidence: ran 95f1cd75e87c: mise exec go -- go test -count=1 -run '^TestRunWritesNoTrace$' ./internal/tui/
- [x] Text of an account that holds escape sequences or invisible format characters is drawn escaped
  Evidence: ran 95f1cd75e87c: mise exec go -- go test -count=1 -run '^TestHiddenCharactersAreEscaped$' ./internal/tui/
- [x] Every row fits at 80x24 and 40x12, with NO_COLOR too
  Evidence: ran 95f1cd75e87c: mise exec go -- go test -count=1 -run '^TestEveryRowFits$' ./internal/tui/
- [x] Opening the TUI and reading tabs writes nothing in the working directory
  Evidence: ran 95f1cd75e87c: env CHROME_PATH=/Applications/Chromium.app/Contents/MacOS/Chromium mise exec go -- go test -tags browser -count=1 -run '^TestTUIShowsOpenTabs$' ./internal/e2e/

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 95f1cd75e87c: mise exec task -- task ci
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 95f1cd75e87c: sh -c 'base=$(git merge-base main HEAD); test -z "$(git diff --diff-filter=D --name-only $base HEAD)" && ! git diff $base HEAD -- "*_test.go" | grep -E "^-[^-]|^[+].*[.]Skip"'
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 95f1cd75e87c: Independent verifier read them at 3a92da2 and passed: help lists only built keys, docs/tui.md marks the rest as proposed. The rebase to 95f1cd7 left the patch identical (git range-diff).
