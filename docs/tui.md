# Terminal UI

Proposed, and not implemented. [design.md](design.md) describes how acred behaves today and stays the design of record for its security. Where this document changes that behavior, it says so under [Changes to the contract](#changes-to-the-contract).

The terminal UI (TUI) is for a person who works with acred in a terminal, on this machine or over SSH: to see the accounts, sign in on an open tab, copy a value, change accounts, and find out what is wrong.

## Principles

1. **Fill first.** Opening it and pressing Enter signs in.
2. **Never wait.** Every store and browser call runs outside the update loop. Moving, going back, and quitting work while one runs.
3. **The same operations.** It is the terminal client of [design.md](design.md#clients), with the same origin check, TOTP queue, results, and errors as the CLI.
4. **A secret is never drawn.** Not when typed, not when copied, and not its length.
5. **Color is never the only signal.** Marks and words carry it under `NO_COLOR` too.

## Starting it

`acred` with no arguments opens the TUI when stdin and stdout are both terminals, and prints help otherwise, as it does now. `acred tui` opens it as well, and takes `--store` and the [browser binding](design.md#browser-binding) flags. Without a terminal, or with `--json`, `acred tui` is a usage error. A broken configuration file is a usage error for both.

## Over SSH

The SSH login is the authentication. The TUI has the access that `acred fill` has in the same shell, and asks for nothing more: a lock on the TUI alone would be passed by running `acred fill` beside it.

| Where                                                | The store                                                                                                                                                                   |
| ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A Mac whose user is logged in at the desktop         | The keychain opens without a prompt                                                                                                                                         |
| A Mac nobody has logged in to                        | `store_unavailable`, with the fix `doctor` gives. It cannot be unlocked over SSH                                                                                            |
| Linux with a keyring and no display                  | `store_denied` while it is locked, with the unlock command `doctor` gives                                                                                                   |
| Linux or macOS with the file store                   | Opens without a prompt, for whoever can read the key file                                                                                                                   |
| The browser is there, but the accounts are kept here | Run acred here. Forward the browser's port with `ssh -L 9222:127.0.0.1:9222 host` and use `--cdp-endpoint http://127.0.0.1:9222`. No account is stored on the other machine |

There is no passphrase, and no SSH server in acred.

## Accounts

```text
 acred  keychain   Chrome 159                                          ssh box
 accounts  3

   ACCOUNT          SITE                         FIELDS                  TAB
 ▎ github           https://github.com           username password totp  ● open
   localhost-3000   http://localhost:*           username password       ● 2 tabs
   aws              https://signin.aws.amazon…   account=1234 pin

 github  https://github.com
 saved at the terminal · Dec 30 14:02

 ✓ Filled username, password · submitted                                 ? help
```

- The title names the store and the bound browser, so that a fill never goes to one the person cannot see, and `ssh` with the host name in an SSH session. A store or browser that fails is marked there with `✗`.
- TAB says how many open tabs of the bound browser the account may be filled on. It is blank when there are none, and `—` when the browser does not answer.
- As the window narrows, FIELDS goes first, and then SITE shrinks. ACCOUNT and TAB stay. The two lines of detail appear only when there is room.
- Tabs are read again every 5 seconds, and after a fill. The store is read at the start, on `r`, and after a change, and never on a timer, since listing a locked Linux keyring asks for it to be unlocked.
- Reading tabs writes nothing. Like `doctor`, it does not create `.acred/.gitignore`; a fill does.
- With no accounts, the list says so and offers `a`.
- If the store fails at the start, Status opens in place of the list.

| Key                                       | Does                                                  |
| ----------------------------------------- | ----------------------------------------------------- |
| `j` `k` `↓` `↑` `g` `G` `ctrl+d` `ctrl+u` | Move                                                  |
| `enter`                                   | [Fill](#filling) and submit                           |
| `F`                                       | Fill with options                                     |
| `y`                                       | [Copy](#copying) a value                              |
| `a` `e` `d`                               | [Add, replace, delete](#changing-accounts)            |
| `s`                                       | [Status](#status)                                     |
| `/`                                       | Filter by alias and origin                            |
| `r`                                       | Read the store and the tabs again                     |
| `?`                                       | Help                                                  |
| `esc`                                     | Cancel what runs, else go back, else clear the filter |
| `q` `ctrl+c`                              | Quit. While typing in a field, only `ctrl+c`          |

## Filling

`enter` is `acred fill <alias>`. One fill runs at a time; its line shows a spinner and the seconds that have passed, since a wait for a one-time code can take 40.

- When the error is `ambiguous_tab`, the tabs it lists open as a menu, and choosing one fills there. URLs are redacted, as in every listing.
- Any other failure stays in the status line, message and code, until the next key.
- `F` offers the fields of the account and `new-password`, whether to submit, and the tab. The defaults are those of the CLI: none chosen is a sign-in, which submits, and a chosen field turns submit off until it is turned on.
- `esc` cancels. The fill clears the secret fields first, as it does when its call is cancelled today.
- Quitting, a signal, and a lost SSH connection cancel it too, and **acred does not exit until that clearing has ended**.

## Copying

`y` opens a menu of the values the account has. `u`, `p`, and `t` choose the username, password, and one-time code at once; named fields, secret or not, are chosen with `j`, `k`, and `enter`.

- Passwords and secret named fields can be copied only where [the person has allowed it](#allowing-secrets). Usernames, named fields that are not secret, and one-time codes can always be copied.
- What is copied is what a fill would enter. A value that comes from a [command](design.md#other-credential-managers) runs it.
- `t` copies a code and never the seed, of which nothing leaves acred. It takes a period from the [TOTP queue](design.md#totp-queue), so that an agent signing in at the same moment gets another code, and so may wait for the next one. The code has at least 10 seconds left. Copying again while it is valid copies the same code.
- A copied password, secret named field, or code is cleared after 45 seconds, and when the TUI quits. The status line counts down. A username, and a named field that is not secret, stays.
- The value never appears in the TUI, an error, or a log.

### Allowing secrets

`tui.copy-secrets` is `deny`, the default, or `allow`. It resolves as [other settings](design.md#configuration) do:

| Level    | Setting                                                |
| -------- | ------------------------------------------------------ |
| Flag     | `acred tui --copy-secrets allow`                       |
| Variable | `ACRED_COPY_SECRETS=allow`                             |
| File     | `tui:` with `copy-secrets: allow` in the configuration |

- It covers passwords and secret named fields, whether they are stored or come from a command. A code is not covered: it works once and expires, and the seed cannot be copied at all. Nor is a username, which every fill leaves in view on the page.
- Under `deny` the menu still lists these values, marked `off`, and choosing one copies nothing and says `Copying secrets is off · set tui.copy-secrets to allow`. The secret is not read and no command runs.
- The setting is read when the TUI starts. Any other value is a usage error, which does not repeat it.
- It is a default against accidents and habit, not a boundary: whoever can run acred can also pass the flag. See [Changes to the contract](#changes-to-the-contract).

### Where it goes

The first that applies:

| When                                               | How                                                                                                                | Clearing                                     |
| -------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ | -------------------------------------------- |
| `TMUX` is set                                      | `tmux load-buffer -w -b acred -`, the value on stdin, then `tmux delete-buffer -b acred`                           | Overwrites with a space                      |
| `SSH_CONNECTION` or `SSH_TTY` is set, or not macOS | OSC 52, which the terminal at the person's end puts on its own clipboard                                           | Overwrites with a space                      |
| macOS                                              | The system pasteboard, marked `org.nspasteboard.ConcealedType`, which clipboard managers honor by not recording it | Clears only if nothing else was copied since |

So over SSH the value lands on the clipboard of the computer the person sits at, not of the one acred runs on.

- **tmux** drops OSC 52 from the programs in it by default (`set-clipboard external`), and with `set-clipboard on` keeps a copy in a paste buffer. `load-buffer -w` reaches the terminal under every setting, and deleting the buffer leaves nothing behind. It needs tmux 3.2; if it fails, acred falls back to OSC 52.
- An empty OSC 52 does not pass through tmux, and terminals differ on what it means. Hence the space.
- **A terminal does not answer an OSC 52.** One that lacks it, such as macOS Terminal, or has it turned off, as iTerm2 does until allowed, ignores it. acred therefore says "Sent to the terminal's clipboard", and says "Copied" only where it knows.
- An SSH session started from inside a local tmux needs `set -s set-clipboard on` in that local tmux, which acred cannot see.
- Clearing by overwriting also replaces something copied in the meantime. Reading the clipboard first would avoid that, but terminals refuse it or ask.
- A connection that is lost leaves the value on the clipboard.

## Changing accounts

```text
 acred › new account
 ▎ Site       github.com                                     https://github.com
   Alias      github.com
   Username   ann
   Password   ••••••••                               typed · generate · command
   TOTP       ••••••••                                            6 digits, 30s
   + field
                                                      ctrl+s save   esc discard
```

- **Add** offers the origin of an open tab that no account fits, if there is exactly one, and suggests the alias as `account add` does. What a site becomes is shown as it is typed.
- **Replace** (`e`) fills in the origins, the alias, and the named fields that are not secret. Every secret is entered again, the username included, because an account changes only as a whole and nothing is read back to be edited. The form says "Replace", lists what the account has now, and what is left empty is removed.
- A password or TOTP secret is shown as eight bullets whatever its length. There is no way to reveal it.
- `tab` moves between fields. On Username, Password, and TOTP, `ctrl+t` changes between typing the value and naming a command that prints it, and on Password also a [generated](design.md#accounts-and-secrets) one. A command is shown as it is typed, as on the command line.
- An `http` site that is not this machine is refused unless "allow http" is checked, which appears only then.
- A refusal is shown at its field and keeps what was typed. No refusal repeats a site, alias, name, or value.
- `esc` asks before it discards a form with something in it.
- **Delete** (`d`) asks, naming the alias and its origins. `y` deletes.
- Replacing and deleting apply only if the account is still the one that was shown. Otherwise they are refused, to be tried again.

An account saved here has `created_via` `cli`.

## Status

The checks of [`acred doctor`](design.md#doctor), with the same messages, codes, and fixes, wrapped to the window. `r` runs them again.

## Handling secrets

- Bubble Tea writes everything typed, and everything drawn, to the file that `TEA_TRACE` names. acred removes that variable from its environment before it starts the TUI.
- A secret being typed is kept only by its form, which drops it when it is saved or discarded. Go cannot promise that memory is wiped.
- Text from accounts, pages, and errors is escaped before it is drawn, control and invisible format characters included, so that none can move the cursor, write to the clipboard, or pose as something else.
- The report that lets a terminal reopen the TUI after a restart (OSC 7577) names the program, its flags, and its directory, and nothing of what was on the screen.

## Changes to the contract

To be made in `design.md` as each part is built:

- **Clients.** A new operation, `reveal`, returns one value of one account. Only the terminal's grant has it, and only the TUI calls it. A password or secret named field takes a second grant, which `tui.copy-secrets` gives, and is `not_permitted` without it. No command prints a stored secret, and the MCP server and the extension stay without it.
- **Trust boundaries.** Until now nothing handed a stored secret back except into a page on an allowed origin. A process that can run acred at a pseudo-terminal, such as an agent with a shell, can now work the TUI and read what it copies: usernames and codes, and passwords too, since it can also set `tui.copy-secrets` for itself. The default keeps a password from being copied by someone who never asked for that, and does not hold against such an agent. It could already fill into a browser of its own making and read the page, so this makes an existing way shorter rather than opening the first. What contains an agent is still what it may run: give it the MCP server and no shell.
- **Interface.** `acred` without arguments at a terminal opens the TUI.
- **Configuration.** A new key, `tui.copy-secrets`, with a flag and a variable, in the published schema too.
- **Deferred.** Showing a stored secret on the screen stays deferred.

## Checked

Before any of it was built:

- On macOS 27.2.1 with the signed bundle, over SSH while the same user was logged in at the desktop: listing, a password fill into headless Chrome 159, and `account rm`, with a temporary account of made-up credentials in the Data Protection keychain. No prompt appeared.
- tmux 3.8, with an attached client in a pseudo-terminal: OSC 52 from a program in it does not reach the client under `set-clipboard external`, the default, or `off`. Under `on` it does, and stays in a buffer. `load-buffer -w` followed by `delete-buffer` reaches the client under all three and leaves no buffer. An empty `load-buffer -w` sends nothing, and one space is sent.
- `NSPasteboard` through purego without cgo, on a pasteboard of its own: text with the concealed type is written and read back, and a clear that compares `changeCount` spares a later copy.
- Bubble Tea 2.2.0 logs raw input when `TEA_TRACE` is set, by its source.

Not checked: the keychain over SSH with nobody logged in at the desktop, or with the screen locked, and which terminals accept OSC 52.
