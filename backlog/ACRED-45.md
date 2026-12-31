---
id: ACRED-45
title: Copy a stored value from the terminal UI
status: todo
type: feature
priority: medium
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
created: 2026-12-31T16:47:20Z
updated: 2026-12-31T17:33:27Z
---

Copy a value of an account from the terminal UI to the clipboard of the computer the person sits at, over SSH and in tmux too. Usernames, named fields that are not secret, and one-time codes can be copied by default. Passwords and secret named fields only once the person sets `tui.copy-secrets` to `allow`.

### Intent
Sometimes acred cannot reach the browser: another computer, a phone, a native application. Other password managers copy for this. It is also the first time acred hands a stored secret back, so the contract changes with it. Design: `docs/tui.md`, sections Copying, with Allowing secrets, and Changes to the contract. The parent item holds the shared decisions and where the sibling projects are.

### Found so far
Checked with tmux 3.8 and an attached client, macOS 27.2.1, and Bubble Tea 2.2.0. The results are under Checked in `docs/tui.md`.
- tmux drops OSC 52 of the programs in it by default. With `set-clipboard on` it forwards it but keeps a paste buffer that any process of the user can read. `load-buffer -w` and then `delete-buffer` works under every setting and leaves nothing. It needs tmux 3.2.
- An empty `load-buffer -w` sends nothing, so clearing overwrites with one space.
- A terminal never says whether it took an OSC 52.
- `NSPasteboard` works without cgo through `purego/objc`, which `internal/confirm/confirm_darwin.go` already uses. The concealed type is honored by convention, by clipboard managers.

### The operation
Add `reveal` and `revealSecrets` to `grant` in `internal/cli/operations.go`. `terminalGrant` has the first. The adapter of the TUI adds the second when `tui.copy-secrets` is `allow`, and no other client has either:

```go
// reveal returns one value of an account, for the person at the terminal. No
// command prints it, and no other client is granted it.
func (o operations) reveal(ctx context.Context, alias, field string) (string, error)
```

- Without `revealSecrets`, a password or a name in `AccountSummary.SecretFields` is `not_permitted`, decided from the metadata: before the secret is read and before any command runs. The operation refuses, not the menu alone.
- `Lookup`, then `Service.Reveal`, which refuses if the account was replaced in between. Values come from the same places as in `Filler.Fill` in `internal/fill/fill.go`, lines 349-424: a stored value, `vault.RunCommand` for a command, or `SecretValues`. A named field that is not secret comes from the summary and reads no secret.
- A code: `Queue.Reserve(alias, period)`, `Wait`, only then read the secret, then `TOTP.CodeAt(reservation.Step)` or the command. Move the check of a command's output, which must be exactly the digits, out of `Fill` so that both use it. Reserve with a `totp.Queue` whose `Margin` is 10 seconds and whose `CacheDir` and `Now` are those of `deps.Queue`, so that it shares the markers.
- `t` pressed again while the code is valid copies it again without another reservation, which would wait for a new period.
- A field the account does not have is `no_value`. No error holds a value.

### The setting
`tui.copy-secrets` is `deny`, the default, or `allow`: a word like those of `extension.save`, not a boolean, since the file takes strings only and a later value may ask first. In `internal/cli/config.go`:

```go
"tui": {keys: map[string]setting{
	"copy-secrets": {def: copyDeny, oneOf: []string{copyAllow, copyDeny}},
}},
```

- It resolves as the store's name does in `selectStore` in `internal/cli/store.go`: `--copy-secrets` if it is set, else `ACRED_COPY_SECRETS` if it is not empty, else the file, else `deny`. A value that is neither word is a usage error naming the setting and not the value. An empty flag is one too.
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
- Quitting cancels a copy that waits for a code, through the adapter's `run`.
- The value is in no message that is printed or logged, and in no error.
- `docs/design.md` says what `docs/tui.md` lists under Changes to the contract, the paragraph on agents with a shell in full.

### Tests
- The routes: tmux before SSH before macOS.
- `reveal` is refused with `not_permitted` for the grants of the MCP server and the extension.
- Under `deny`, a password and a secret named field are refused with no read of the secret and no command run, and a username and a code are not. Under `allow` all are copied.
- The setting: the flag over the variable over the file, `deny` without any, and a bad value refused without being repeated.
- After a copy, neither the view nor the status line holds the value.
- A copied code and a fill of the same account get different periods.
- macOS, on a pasteboard of its own: a clear spares a later copy.

### Out of scope
Showing a value, copying a TOTP seed, a CLI command that prints or copies, `wl-copy` and `xclip`, GNU Screen, reading the clipboard.

## Acceptance criteria

- [ ] Usernames, named fields that are not secret, and one-time codes can be copied without any setting, stored or from a command, and the seed never can
- [ ] The value goes by tmux load-buffer in tmux, leaving no paste buffer, by OSC 52 over SSH and off macOS, and by the concealed pasteboard on macOS
- [ ] A copied password, secret named field, or code is cleared after 45 seconds and on quitting, and on macOS only if nothing else was copied since
- [ ] A copied code has at least 10 seconds left and is never a period that a fill was given, and copying again while it is valid copies the same one
- [ ] The MCP server and the extension are refused the operation with not_permitted, and no command prints a stored value
- [ ] No view, status line, error, or process argument holds a copied value
- [ ] docs/design.md describes the operation and what it means for an agent with a shell
- [ ] Passwords and secret named fields can be copied only with tui.copy-secrets set to allow, by the --copy-secrets flag, ACRED_COPY_SECRETS, or the configuration file, in that order; otherwise they are listed as off, and choosing one reads no secret, runs no command, and names the setting
- [ ] The published schema, docs/design.md, and the help of acred tui describe the setting and its default

## Definition of done

- [ ] task ci passes on the final commit
- [ ] No test was deleted, skipped, or weakened
- [ ] README, docs, and command help describe only implemented behavior; docs/design.md matches any contract the task settled

## Notes

ACRED-50 gives the extension its own way to show and copy stored values, under extension.reveal (docs/extension-accounts.md). It uses the same reveal operation, code reservation, and macOS pasteboard as this item: whichever is done first builds them, and the other uses them. If ACRED-50 is done first, the criterion and test here that the extension is refused hold for the MCP server only.
