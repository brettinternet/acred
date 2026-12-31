---
id: ACRED-45
title: Show and copy an account's values in the terminal UI
status: in-progress
type: feature
priority: high
labels: [cli, security, config]
parent: ACRED-42
blocked_by: [ACRED-44]
refs: [docs/tui.md]
files:
  - internal/tui/
  - internal/clipboard/
  - internal/cli/tui.go
  - internal/cli/operations.go
  - internal/fill/fill.go
  - docs/design.md
  - internal/cli/config.go
  - schema/config.schema.json
  - internal/cli/person.go
  - internal/confirm/
created: 2026-12-31T16:47:20Z
updated: 2026-12-31T23:39:49Z
---

Open an account in the terminal UI to see what it holds, and show a value or copy it to the clipboard of the computer the person sits at, over SSH and in tmux too. The username, named fields that are not secret, and one-time codes need no approval. A password or a secret named field takes Touch ID each time, unless `tui.reveal` says otherwise.

### Intent
Sometimes acred cannot reach the browser: another computer, a phone, a native application. Other password managers show and copy for this. It is also the first time the terminal hands a stored secret back, so the contract changes with it. Design: `docs/tui.md`, sections An account, with Passwords and secret fields and Where a copy goes, and Changes to the contract. The parent item holds the shared decisions and where the sibling projects are.

This item builds `view`, `reveal`, the reserved code, the approval, and the macOS pasteboard, with nothing in them of one client. ACRED-49 and ACRED-50 come later and give the extension the same two operations, under `extension.reveal`.

### Found so far
Checked with tmux 3.8 and an attached client, macOS 27.2.1, and Bubble Tea 2.2.0. The results are under Checked in `docs/tui.md`.
- tmux drops OSC 52 of the programs in it by default. With `set-clipboard on` it forwards it but keeps a paste buffer that any process of the user can read. `load-buffer -w` and then `delete-buffer` works under every setting and leaves nothing. It needs tmux 3.2.
- An empty `load-buffer -w` sends nothing, so clearing overwrites with one space.
- A terminal never says whether it took an OSC 52.
- `NSPasteboard` works without cgo through `purego/objc`, which `internal/confirm/confirm_darwin.go` already uses. The concealed type is honored by convention, by clipboard managers.

### The operations
In `internal/cli/operations.go`, each with a field of `grant` that only the terminal UI's grant (ACRED-43) and, once ACRED-49 and ACRED-50 are done, the extension's grant have. `terminalGrant` does not:

```go
// view returns the username and what the metadata holds. It says which values
// come from a command, and runs none.
func (o operations) view(ctx context.Context, alias string) (accountDetail, error)

// reveal returns one value of an account, for the person who asked. No command
// prints it.
func (o operations) reveal(ctx context.Context, alias, field string) (string, error)
```

- `view` reads the whole item, since whether a value is a command is in the secret. The username is in the metadata since ACRED-52, unless it comes from a command.
- The grant also carries the word of the setting. `deny`, its zero value, refuses a password or a name in `AccountSummary.SecretFields` with `not_permitted`; `confirm` asks; `allow` goes on. This is decided from the metadata: before the secret is read and before any command runs. The operation refuses, not the view alone.
- `Lookup`, then `Service.Reveal`, which refuses if the account was replaced in between. Values come from the same places as in `Filler.Fill` in `internal/fill/fill.go`, lines 349-424: a stored value, `vault.RunCommand` for a command, or `SecretValues`. A named field that is not secret comes from the summary and reads no secret.
- A code: `Queue.Reserve(alias, period)`, `Wait`, only then read the secret, then `TOTP.CodeAt(reservation.Step)` or the command. Move the check of a command's output, which must be exactly the digits, out of `Fill` so that both use it. Reserve with a `totp.Queue` whose `Margin` is 10 seconds and whose `CacheDir` and `Now` are those of `deps.Queue`, so that it shares the markers.
- A code shown or copied again while it is valid is the same one, without another reservation, which would wait for a new period.
- A field the account does not have is `no_value`. No error holds a value.

### The approval
- `d.approve` in `internal/cli/person.go` holds one question at a time and gives the person two minutes, which is right here too, but it reads `extension.save` again after the answer. Take the setting out of it.
- `confirm.Change` and its `Text` know `save` and `remove`. Add showing and copying one field of an account: `copy the password of the account "github"`.
- **`SSH_CONNECTION` or `SSH_TTY` decides before anything is asked.** The system may say that it can ask while the dialog would open on the screen of the other computer. Otherwise there is no way to ask when `Confirmer` is nil or reports `ErrUnavailable`; `available` in `confirm_darwin.go` finds that out without showing a dialog, which is what marks a value `off`.
- `esc` and quitting end the context, which withdraws the dialog.
- Not known: whether the dialog opens for a program inside tmux. Try it by hand, and refuse there as over SSH if it does not.

### The setting
`tui.reveal` is `confirm`, the default, `allow`, or `deny`, as `extension.reveal` is. In `internal/cli/config.go`:

```go
"tui": {keys: map[string]setting{
	"reveal": {def: revealConfirm, oneOf: []string{revealConfirm, revealAllow, revealDeny}},
}},
```

- It resolves as the store's name does in `selectStore` in `internal/cli/store.go`: `--reveal` if it is set, else `ACRED_TUI_REVEAL` if it is not empty, else the file, else `confirm`. Any other value is a usage error naming the setting and not the value. An empty flag is one too.
- The flag is on `acred tui`. Bare `acred` takes the variable and the file.
- Add the key to `schema/config.schema.json`, with a description that names the flag and the variable. The test in `config_test.go` that compares the two fails until then.
- The flag belongs in the command that OSC 7577 reports, if it was given.

### The clipboard
A package `internal/clipboard`, whose choice of route takes the environment as an argument so that it can be tested:

```go
// tmux: the value goes in on stdin, never in an argument, which ps shows.
load := exec.CommandContext(ctx, "tmux", "load-buffer", "-w", "-b", "acred", "-")
load.Stdin = strings.NewReader(value)
err := load.Run()
_ = exec.Command("tmux", "delete-buffer", "-b", "acred").Run() // even if ctx has ended
```

OSC 52 goes through the program, so that it is written between frames. Return `tea.SetClipboard(value)` from `Update`; backlog writes the sequence itself in `osc52`, `internal/tui/edit.go` 1315, which v2 no longer needs.

macOS, which ran as shown on a pasteboard from `pasteboardWithUniqueName`. Load AppKit with `purego.Dlopen` once, as `confirm_darwin.go` loads its frameworks:

```go
board := objc.ID(objc.GetClass("NSPasteboard")).Send(objc.RegisterName("generalPasteboard"))
board.Send(objc.RegisterName("clearContents"))
objc.Send[bool](board, objc.RegisterName("setString:forType:"), nsString(value), nsString("public.utf8-plain-text"))
objc.Send[bool](board, objc.RegisterName("setString:forType:"), nsString(""), nsString("org.nspasteboard.ConcealedType"))
mine := objc.Send[int](board, objc.RegisterName("changeCount"))

// Later. Something copied since is not ours to clear.
if objc.Send[int](board, objc.RegisterName("changeCount")) == mine {
	board.Send(objc.RegisterName("clearContents"))
}
```

Release the strings, as `confirm_darwin.go` does.

### Requirements
- As `docs/tui.md` says, the three routes and their wording included: "Copied" only where acred knows.
- A password, secret named field, or code is cleared after 45 seconds and before the TUI ends on `q` or `ctrl+c`. For OSC 52 that means `tea.Sequence(tea.SetClipboard(" "), tea.Quit)`. A second copy restarts the time.
- A shown value is drawn escaped, as other text is. It hides after 45 seconds, when its code ends, and when the person leaves the account, and the model then no longer holds it. One value is shown at a time.
- Quitting cancels what waits for a code or an approval, through the adapter's `run`.
- Where a value cannot be had it is marked `off`, and choosing it says why and names the setting.
- The value is in no message that is printed or logged, and in no error.
- `docs/design.md` says what `docs/tui.md` lists under Changes to the contract, the paragraph on agents with a shell in full.

### Tests
- The routes: tmux before SSH before macOS.
- `view` and `reveal` are refused with `not_permitted` for the grant of the MCP server.
- `confirm` asks before the secret is read, a command runs, or a code is reserved, and none of that happens when it is declined, over SSH, or with no way to ask. `deny` refuses without asking, and `allow` does not ask. A username and a code are never asked about.
- The setting: the flag over the variable over the file, `confirm` without any, and a bad value refused without being repeated.
- After a copy, neither the view nor the status line holds the value. After a shown value hides, no view does.
- A code shown or copied and a fill of the same account get different periods.
- macOS, on a pasteboard of its own: a clear spares a later copy.

### Out of scope
Showing or copying a TOTP seed, one approval that lasts for several values, a CLI command that prints or copies, `wl-copy` and `xclip`, GNU Screen, reading the clipboard.

## Acceptance criteria

- [x] Opening an account shows its username, named fields that are not secret, and sites, and of each secret only that it is there or comes from a command, which is not run
  Evidence: ran 4b723291a6e6: mise exec -- go test -count=1 ./internal/cli ./internal/tui -run 'TestRevealTakesAnApproval|TestSecretsDoNotStay|TestRevealIgnoresTheSettingForAgents' # view tests; pseudo-terminal frames of this were driven at 13c42d1, before the rebase onto ACRED-53
- [x] The value goes by tmux load-buffer in tmux, leaving no paste buffer, by OSC 52 over SSH and off macOS, and by the concealed pasteboard on macOS
  Evidence: ran 4b723291a6e6: mise exec -- go test -count=1 ./internal/clipboard # route order, a tmux server of the test's own with no buffer left, a pasteboard of its own with the concealed type; pseudo-terminal frames of this were driven at 13c42d1, before the rebase onto ACRED-53
- [x] A copied password, secret named field, or code is cleared after 45 seconds and on quitting, and on macOS only if nothing else was copied since
  Evidence: ran 4b723291a6e6: mise exec -- go test -count=1 ./internal/tui ./internal/clipboard -run 'TestSecretsDoNotStay|TestClearSparesALaterCopy|TestTmuxKeepsNoBuffer' # TestSecretsDoNotStay: two quit keys in a row, and a quit while the 45s space is on its way, leave the clearing to Run; it fails with the old quit put back. Also the built acred over OSC 52 in my own tmux server: copy a password then qq, C-c C-c, or q C-c in one read, 15 times each, the clearing space was written all 45 times. tmux and pasteboard clear on exit is in tui.Run, not under test
- [x] A code shown or copied has at least 10 seconds left and is never of a period that a fill was given, and asking again while it is valid gives the same one; the seed can be neither shown nor copied
  Evidence: ran 4b723291a6e6: mise exec -- go test -count=1 ./internal/cli -run TestRevealedCodeTakesItsOwnPeriod
- [x] The MCP server is refused both operations with not_permitted, and no command prints a stored value
  Evidence: ran 4b723291a6e6: sh -c 'mise exec -- go test -count=1 ./internal/cli -run TestRevealIsOutsideOtherGrants && ! rg -n "\.(reveal|view)\(ctx" internal/cli -g "!*_test.go" -g "!tui.go" -g "!reveal.go"'
- [x] No view, status line, error, or process argument holds a copied value, and a shown one is gone after 45 seconds, when its code ends, and when the account is left
  Evidence: ran 4b723291a6e6: sh -c 'mise exec -- go test -count=1 ./internal/tui -run "TestSecretsDoNotStay|TestHiddenCharactersAreEscaped" && test "$(rg -c "exec.Command" internal/clipboard/clipboard.go)" = 2 && rg -q "load.Stdin = strings.NewReader\(value\)" internal/clipboard/clipboard.go' # views and status line by test; the only process given a value is tmux load-buffer, on stdin; a shown value cut by a 60x10 window was marked "cut off" in the built acred
- [x] docs/design.md describes the operations and what they mean for an agent with a shell
  Evidence: ran 4b723291a6e6: sh -c 'rg -q "#### Showing and copying" docs/design.md && rg -q "agent with a shell, can read usernames" docs/design.md && rg -q "reveal. returns one value of one account" docs/design.md && rg -q "is opened, shown, and copied in the terminal UI as" docs/design.md'
- [x] A password or secret named field takes an approval in the system's dialog each time by default, as tui.reveal says, set by the --reveal flag, ACRED_TUI_REVEAL, or the configuration file, in that order; without the approval no secret is read, no command runs, and no code is reserved
  Evidence: ran 4b723291a6e6: mise exec -- go test -count=1 ./internal/cli ./internal/confirm -run 'TestRevealTakesAnApproval|TestRevealSetting|TestText|TestRevealIgnoresTheSettingForAgents' # the system dialog itself was not opened; that check is the Human entry on ACRED-42
- [x] The published schema, docs/design.md, and the help of acred tui describe the setting and its default
  Evidence: ran 4b723291a6e6: sh -c 'mise exec -- go test -count=1 ./internal/cli -run TestConfig && rg -q "ACRED_TUI_REVEAL" schema/config.schema.json docs/design.md && mise exec -- go run ./cmd/acred tui --help | rg -q "confirm, the"'
- [x] Over SSH, off macOS, and wherever acred cannot ask, confirm shows these values as off, and choosing one says why and names the setting
  Evidence: ran 4b723291a6e6: mise exec -- go test -count=1 ./internal/cli -run TestRevealTakesAnApproval # a nil Confirmer and ErrUnavailable are covered by the test; pseudo-terminal frames of this were driven at 13c42d1, before the rebase onto ACRED-53

## Definition of done

- [x] task ci passes on the final commit
  Evidence: ran 4b723291a6e6: task ci # task ci and task test:browser (Chromium) passed at this head
- [x] No test was deleted, skipped, or weakened
  Evidence: ran 4b723291a6e6: sh -c '! git diff cca2e2a HEAD -- "*_test.go" | rg "^-func Test|^-.*t\.(Error|Fatal|Skip)"' # compared with cca2e2a, the ACRED-53 head this is rebased on; the one rewritten end of TestSecretsDoNotStay asserted the old quit sequence, and now asserts that Run is left to clear, with more cases
- [x] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled
  Evidence: claimed 4b723291a6e6: README, design.md, tui.md, extension docs, and acred tui help read for statements this change made false; editing stays marked proposed
