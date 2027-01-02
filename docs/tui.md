# Terminal UI

Implemented. [design.md](design.md) describes how acred behaves and stays the design of record for its security. [Changes to the contract](#changes-to-the-contract) says where the terminal UI changed it.

The terminal UI (TUI) is for a person who works with acred in a terminal, on this machine or over SSH: to see the accounts, sign in on an open tab, see or copy a value, change accounts, bring accounts in from a file, back them up, and find out what is wrong. Looking at an account and editing it work as they do [in the extension](extension-ui.md#view-add-edit-and-remove).

## Principles

1. **Fill first.** Signing in takes one key from the list.
2. **Never wait.** Every store and browser call runs outside the update loop. Moving, going back, and quitting work while one runs.
3. **The same operations.** It is the terminal client of [design.md](design.md#clients), with the same site check, TOTP queue, results, and errors as the CLI. It is a person's client, as the popup is, with a grant of its own: what an account allows agents does not apply to it, as it does to `acred fill`.
4. **A secret is drawn only when asked for.** Not as it is typed or copied, and not its length.
5. **Color is never the only signal.** Marks and words carry it under `NO_COLOR` too.

## Starting it

`acred` with no arguments opens the TUI when stdin and stdout are both terminals, and prints help otherwise, as it does now. `acred tui` opens it as well, and takes `--store`, [`--reveal`](#passwords-and-secret-fields), and the [browser binding](design.md#browser-binding) flags. Without a terminal, or with `--json`, `acred tui` is a usage error. A broken configuration file is a usage error for both.

## Over SSH

The SSH login is the authentication. The TUI has the access that the shell already gives, and asks for nothing more: a lock on the TUI alone would be passed by running acred's commands beside it.

| Where                                                | The store                                                                                                                                                                   |
| ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A Mac whose user is logged in at the desktop         | The keychain opens without a prompt                                                                                                                                         |
| A Mac nobody has logged in to                        | `store_unavailable`, with the fix `doctor` gives. It cannot be unlocked over SSH                                                                                            |
| Linux with a keyring and no display                  | `store_denied` while it is locked, with the unlock command `doctor` gives                                                                                                   |
| Linux or macOS with the file store                   | Opens without a prompt, for whoever can read the key file                                                                                                                   |
| The browser is there, but the accounts are kept here | Run acred here. Forward the browser's port with `ssh -L 9222:127.0.0.1:9222 host` and use `--cdp-endpoint http://127.0.0.1:9222`. No account is stored on the other machine |

There is no passphrase, and no SSH server in acred.

## The title row

```text
 acred  [Accounts] 9  Activity ▲ 1  Status ✗         keychain  Chrome 159  ssh box
```

The three screens are tabs. The chosen one is in brackets, with the number of its rows, and with a filter how many of all it keeps and the filter itself, such as `[Accounts] 1/9 /git`.

| Key         | Does                                                            |
| ----------- | --------------------------------------------------------------- |
| `1` `2` `3` | [Accounts](#accounts), [Activity](#activity), [Status](#status) |
| `gt` `gT`   | The next and the previous one, around the ends                  |

- Each keeps its selection and its filter. Activity selects its newest entry until you move, and then stays on the entry you chose while newer ones come in above it.
- **Activity** has `▲` and the number of times an agent was refused in the last 10 minutes, each until a sign-in on its site succeeds or you open the tab. It goes by [the rule of the popup](design.md#activity). The record is read at the start, on `R`, after a fill, a change, and a value that was shown or copied, and when the tab or an account is opened, and no store is read for it.
- **Status** has `▲` where a check warns and `✗` where one fails.
- An open account, a form, a file, and a backup show no tabs. From an open account the keys still change them, `gt` and `gT` going from the tab it was opened from. In the others a number is typed or does nothing, and `esc` is the way back.
- **The store and the bound browser** are named on every screen, so that a fill never goes to one the person cannot see, and `ssh` with the host name in an SSH session. A store or browser that fails is marked there with `✗`.
- As the window narrows, the tabs give up their room to those: first the ones that are not chosen, of which only those with a mark stay, by their key, as `2 ▲ 1`; then the name of acred; then those marks; and then the count and the filter, which go to the status line. Where not even the store and the browser fit, a host name longer than half of the row goes, and then the browser is cut.

## Accounts

```text
 acred  [Accounts] 3  Activity  Status            keychain  Chrome 159  ssh box

    NAME             USERNAME   SITE                            AGENTS
 Open in Chrome
▎●  github           ann        https://github.com              allow
 ●2 localhost-3000   admin      http://localhost:*              allow

 Other accounts
    aws              ann        https://signin.aws.amazon.com   deny

 github  ann · https://github.com
 password totp · saved at the terminal · Dec 30 14:02

 ✓ Filled username, password · submitted                      f sign in  ? help
```

- AGENTS is what [agents may do with the account](design.md#what-agents-may-do-with-an-account): `allow`, the default, which is faint, `confirm`, or `deny`. `/` finds accounts by the whole word, as `deny` those that agents may not use.
- `●` marks an account that may be filled [by you](design.md#one-account-across-a-website) on an open tab of the bound browser, which includes other hosts of a website. A number after it says on how many, if more than one. The mark is `…` until the browser has answered once, and `—` when it does not answer.
- **The accounts that an open tab fits come first**, under "Open in" and the browser, and the rest under "Other accounts", each part in the order of the names. The cursor starts on the first of them. Where no tab fits, or the browser does not answer, as the list is put in order, there is one list without headings. The filter looks in both parts, and a part with nothing in it goes, with its heading.
- **No row moves as tabs open and close**, since `f` sends a password: only the marks change. The list is put in order when the browser first answers, on `R`, and after a fill, and not if you move or filter before the tabs are read. After `R` and a fill the same account stays selected. When the store is read after a change, each account stays in its part, and a new one joins the part it fits if there are two.
- As the window narrows, a long SITE is cut first, then USERNAME goes, and then AGENTS, which is still there at 80 columns. NAME and the mark stay. A site that is cut loses its `https://`. The two lines of detail, which name the fields of the selected account, appear only when there is room, as at 80×24, and not where [the account is beside the list](#beside-the-list).
- Tabs are read again every 5 seconds, and after a fill. The store is read at the start, on `R`, and after a change, and never on a timer, since listing a locked Linux keyring asks for it to be unlocked.
- Reading tabs writes nothing. Like `doctor`, it does not create `.acred/.gitignore`; a fill does.
- With no accounts, the list says so and offers `a`.
- An account or token that [cannot be read](design.md#an-account-that-cannot-be-read) is named in a line above the list, and [Status](#status) says why and what to do.
- If the store fails at the start, Status opens in place of the list.

| Key                                        | Does                                                      |
| ------------------------------------------ | --------------------------------------------------------- |
| `j` `k` `↓` `↑` `gg` `G` `ctrl+d` `ctrl+u` | Move                                                      |
| `[` `]`                                    | Previous or next part of the list                         |
| `enter` `l` `→` `tab`                      | [Open](#an-account), to see and copy its values           |
| `u` `p` `t`                                | [Copy](#an-account) the username, password, or TOTP code  |
| `f`                                        | [Sign in](#filling)                                       |
| `F`                                        | Fill with options                                         |
| `a` `e` `d`                                | [Add, edit, remove](#changing-accounts)                   |
| `i`                                        | [Import or restore](#import-and-restore) a file           |
| `b`                                        | [Back up](#backup) every account                          |
| `1` `2` `3` `gt` `gT`                      | [Change tabs](#the-title-row)                             |
| `/`                                        | Filter by name, username, site, and AGENTS                |
| `R`                                        | Read the store, the tabs, and the activity again          |
| `?` `:`                                    | [Find a key or an action](#finding-an-action), and run it |
| `esc` `ctrl+g`                             | Cancel what runs, else clear the filter, else go back     |
| `q` `ctrl+c`                               | Quit. While typing in a field, only `ctrl+c`              |

`q` quits from the lists and views. It does nothing while typing in a field or in the list of actions, while a file is read or a backup approved, while accounts or a backup are written, and on the screen of a made passphrase, which one key must not lose. `ctrl+c` quits everywhere, and asks first where a form or the choices of a file would be discarded. `ctrl+g` does what `esc` does everywhere. `gg` is `g` twice, and `gt` is `g`, then `t`; any other key after a first `g` does nothing. Wherever `j` and `k` move, so do the other keys of that row, and `ctrl+n` `ctrl+p`, `ctrl+f` `ctrl+b`, `pgdn` `pgup`, `home`, and `end`.

## Finding an action

```text
╭ github ──────────────────────────────────────────────╮
│ › 2fa▏                                               │
│                                                      │
│ ▎ Copy TOTP code                                   t │
│   Show TOTP code                                   v │
╰──────────────────────────────────────────────────────╯
```

`?` and `:` open a list of the actions and their keys over the screen, titled with the selected account. They do so on the lists and views, in an open account, and on a made passphrase. Where they are typed text, as in a form, the status line names the keys.

| Key                       | Does                                 |
| ------------------------- | ------------------------------------ |
| typing                    | Filter by name, key, and other words |
| `↓` `↑` `ctrl+n` `ctrl+p` | Move                                 |
| `enter`                   | Run the action                       |
| `esc` `ctrl+g`            | Close                                |

- Each typed word is looked for on its own, in any order: `2fa` and `otp` find the TOTP code, `login` signing in, and `delete` removing. An action whose whole key was typed comes first.
- The actions of the selected account come first, then the others of the screen, and then those of other screens, among them the keys of the form, the import, and the passphrase of a backup. Those name where they work beside the key, and `enter` does nothing on them.
- From the accounts, showing the password or TOTP code runs as well, in the account, which opens.
- An action that cannot run says why in place of its key, such as `no TOTP`, and `enter` does nothing.
- If the account or the screen under the list changes meanwhile, nothing runs there, and the actions say `changed`.
- Opening the list hides a shown value and cancels one that is waited for, as leaving the account does. While a previous password is put back, it does not open.

## Filling

`f` signs in with the selected or open account, [through all its pages](design.md#following-a-sign-in), as `acred fill <name>` does. Where no open tab fits the account, or the one that does has no sign-in form and the account has a page kept, it [opens the account's page](design.md#opening-the-page) and signs in there, which `F` does not. One fill runs at a time, and `f` and `F` meanwhile do nothing; the status line shows a spinner, what is waited for, and the seconds that have passed, since a wait for a TOTP code can take 40. How it ended is read whole. [What is said for each way of opening a page](design.md#opening-the-page).

- When the error is `ambiguous_tab`, the tabs it lists open as a menu, over the list or below the open account, and choosing one fills there. If another account was selected or opened meanwhile, or the [list of actions](#finding-an-action) is open, the error is shown instead, and `f` on the account of the fill offers the tabs again. A tab is shown by its address without query, fragment, and user info, [as a person is shown it](design.md#tab-and-account-selection). A screen too narrow for it cuts the middle, and where two rows would then read the same, shows each from near where they differ.
- Where acred cannot safely submit, `f` fills what is clear and leaves the rest to the person, as [the extension does](design.md#filling-as-a-person). The line then says that the form was not submitted.
- Any other failure stays in the status line, message and code, until the next key.
- `F` offers the fields of the account that an input takes, so not `passkey`, and `new-password`, whether to submit, and the tab. The defaults are those of the CLI: none chosen is a sign-in, which submits, and a chosen field turns submit off until it is turned on. `space` changes an option, and `h` and `l` also change the tab. `password` and `new-password` are one value, so choosing one drops the other. `enter` fills.
- A fill that succeeds says what was filled, whether it was submitted, over how many pages, and why a sign-in stopped short and what to do, until the next key.
- `esc` cancels. A fill that has not ended first [clears the secrets it wrote](design.md#cleanup) from a page it can still reach, whether or not it was to submit.
- Quitting, a signal, and a lost SSH connection cancel it too, and **acred does not exit until that clearing has ended**.

## An account

```text
 acred                                                     keychain  Chrome 159

 github

   Username   ann                                                            u
 ▎ Password   ••••••••                                                       p
   Previous   ▸
   TOTP code  492 817                                                   18s  t
   account    123456789012
   pin        ••••••••

   Site       github.com
   Agents     allow
   Open tab   github.com/login                                               f

   Recent
   20:47  claude-code  fill  ok
   Jan 1  codex        fill  not_permitted

   saved at the terminal · Dec 30 14:02

 ✓ Copied the TOTP code · clears in 45s             enter copy  v show  esc back
```

`enter` opens it from the list. `u`, `p`, and `t` copy from the list too, without opening it.

Below the values are its sites, without `https://`, its [setting for agents](design.md#what-agents-may-do-with-an-account), where `f` signs in, and the last three entries of the [record of activity](#activity) for it. From 40 columns, a key is drawn beside what it acts on. Where the window is too low for all of it, moving to the last value brings the rest into view.

Where `f` signs in is `Open tab`, the first three open tabs it may be filled on and the number of the others. Where there is none, or the browser does not answer, it is `Opens`, the [page to open](design.md#opening-the-page), if one is kept that is not the root.

### Beside the list

```text
 acred  [Accounts] 3  Activity ▲ 1  Status                                                keychain  Chrome 159

    NAME             USERNAME   SITE                      AGENTS │ github
 Open in Chrome                                                  │
▎●  github           ann        https://github.com        allow  │   Username   ann                         u
 ●  localhost-3000   admin      http://localhost:*        allow  │   Password   ••••••••                    p
                                                                 │   TOTP code  ••••••                      t
 Other accounts                                                  │
    aws              ann        signin.aws.amazon.com     deny   │   Site       github.com
                                                                 │   Agents     allow
                                                                 │   Open tab   github.com/login            f
                                                                 │
                                                                 │   Recent
                                                                 │   20:47  claude-code  fill  ok
                                                                 │
                                                                 │   saved at the terminal · Dec 30 14:02
```

In a window of 110 columns or more, the selected account is in a pane at the right of the list, and follows the cursor. In a narrower one, an opened account takes the whole window, with the same rows and keys. A window that is made wider or narrower keeps the account, the selected value, and a shown one.

- **Moving in the list reads nothing from the store.** The pane has what the list knows. Opening the account reads its secret, and only then are there the previous passwords, and `off` and `from a command` beside a password or TOTP code. Until it is read, the account says `Reading…`.
- `▎` is where the keys go: in the list, or on a value of the account. `tab` and `shift+tab` both go from one to the other. The list then marks the open account with `›`.
- An account opened from [Activity](#activity) is selected in the list too. The list keeps the row of the open account, whatever the filter.

| Key                       | Does                                              |
| ------------------------- | ------------------------------------------------- |
| `j` `k` `↓` `↑`           | Move between the values                           |
| `enter` `y`               | Copy the value                                    |
| `u` `p` `t`               | Copy the username, password, or TOTP code at once |
| `J` `K`                   | Open the next or the previous account of the list |
| `h` `←` `tab` `backspace` | Go back                                           |
| `/`                       | Go to the accounts and filter them                |
| `1` `2` `3` `gt` `gT`     | [Change tabs](#the-title-row)                     |
| `v`                       | Show the value, or hide it                        |
| `f` `F`                   | [Sign in, fill with options](#filling)            |
| `e` `d`                   | [Edit, remove](#changing-accounts)                |
| `U`                       | Use the selected previous password again          |
| `R`                       | Read again, as on the list                        |
| `?` `:`                   | [Find an action](#finding-an-action)              |
| `esc`                     | Cancel what runs, else go back                    |

- The username and the further fields that are not secret are in view. A secret is eight bullets whatever its length, and a TOTP code six.
- Passwords and secret further fields are shown and copied as [`tui.reveal`](#passwords-and-secret-fields) says. The rest always can be.
- "Previous", under the password, opens and closes the [previous passwords](design.md#previous-passwords), each by when it was replaced. They are shown and copied as the password is.
- What is shown or copied is what a fill would enter. A value that comes from a [command](design.md#other-credential-managers) runs it, and opening the account does not.
- A TOTP code is the current one, and the TOTP secret is never shown or copied. It takes a period from the [TOTP queue](design.md#totp-queue), so that an agent signing in at the same moment gets another code, and so may wait for the next one. It has at least 10 seconds left when it is first given. Showing or copying again while it is valid gives the same code.
- A shown value hides after 45 seconds, when its code ends, when the person leaves the account, by `J` and `K` too, and when the TUI quits.
- A copied password, secret further field, TOTP code, or passphrase of a backup is cleared after 45 seconds, and when the TUI quits. The status line counts down. A username, and a further field that is not secret, stays.
- A copied value is not drawn, and no error or log holds a value.
- One value is shown, and one is waited for, at a time. Leaving the account cancels what is waited for, and so does moving to another in the list. A value copied from the list is of the account that was selected when the key was pressed.

### Passwords and secret fields

`tui.reveal` takes the values of [`extension.reveal`](design.md#showing-and-copying-in-the-popup), and resolves as [other settings](design.md#configuration) do:

| Level    | Setting                                          |
| -------- | ------------------------------------------------ |
| Flag     | `acred tui --reveal allow`                       |
| Variable | `ACRED_TUI_REVEAL=allow`                         |
| File     | `tui:` with `reveal: allow` in the configuration |

- `confirm`, the default, asks each time with Touch ID or the login password, in the [system's dialog](design.md#the-confirmation). The status line says `Waiting for approval…`, and `esc` withdraws the question. `allow` does not ask. `deny` refuses.
- It covers passwords and secret further fields, stored or from a command. A TOTP code is not covered: it works once and expires. Nor is a username, which every fill leaves in view on the page.
- **Over SSH there is no one to ask**, since the dialog would open on the screen of the other computer. Nor is there on Linux, or on a Mac nobody is logged in to. There `confirm` refuses, and `allow` is the way.
- Where these values cannot be had they are marked `off`, and choosing one says why and what to do, such as `No Touch ID over SSH · set tui.reveal to allow`. The secret is not read and no command runs.
- The setting is read when the TUI starts. Any other value is a usage error, which does not repeat it.
- It guards against accidents, habit, and someone at an unlocked computer. It is not a boundary: whoever can run acred can also pass the flag. See [Changes to the contract](#changes-to-the-contract).

### Where a copy goes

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
 acred                                                     keychain  Chrome 159

 edit github

   Name        github                                                      saved
   Site        https://github.com                          saved · whole website
   Site        https://gist.github.com                       new · whole website
   + site
   Username    ann                                                         saved
 ▎ Password    ••••••••                                                    typed
   TOTP secret                                                removed when saved
   account     123456789012                                                saved
   pin         ••••••••                                          saved
   + field
   Agents      allow                                                       saved

 ctrl+s save  ctrl+t source  ctrl+o show  ctrl+r restore  esc discard
```

One form adds and edits. Adding starts with nothing saved. A changed name renames the account. **Agents** is whether agents may use it: `allow`, `confirm`, or `deny`, the words of [`extension.save`](design.md#configuration). `ctrl+t` changes it, and on a site changes how much of the website it covers: `only this host`, `whole website`, or `whole website, agents too`.

- **Add** offers the site of an open tab that no account fits, if there is exactly one, and suggests the name as `account add` does. What a site becomes is shown as it is typed. A path typed with a site is the [page to open](design.md#opening-the-page), which an edit shows in the row of its site, and not a limit on where the account is filled. A name that is taken is refused at its field, since `e` is how an account is changed. Where an account of the website has the typed username, [it is offered instead](design.md#one-account-across-a-website).
- **Edit** (`e`) opens filled in, and **what is not touched stays**. A saved secret is eight bullets marked `saved`, and its value is not in the form. The first key replaces the whole of it. Clearing a field removes it, and it then says `removed when saved`. `ctrl+r` puts back what was saved, in any field.
- The right side says what a save will do with each value: `saved` stays, `typed`, `generated`, or `command` replaces it, and `removed when saved` drops it. A saved value whose type is changed, with nothing typed yet, stays, marked `saved value stays` or `saved command stays`. A passkey is there as `kept`, and cannot be typed. Where an edit leaves an account that has tokens without a command, which takes them from it, a `Tokens` row names them, `removed when saved`.
- `tab`, `enter`, and `↓` move to the next field, and `shift+tab` and `↑` to the previous one. On Username, Password, and TOTP secret, `ctrl+t` changes between typing the value and naming a command that prints it, and on Password also a [generated](design.md#accounts-and-secrets) one. A command is shown as it is typed, as on the command line. A saved one is marked `saved · command` and not shown, since it can hold a token.
- `ctrl+o` shows and hides a secret that was typed. A saved one is shown in [the account](#an-account).
- **`+ site`** and **`+ field`** add a line with `enter`. A field has a name and a value and starts as secret, because agents can list the ones that are not; `ctrl+t` changes that, and empties a value typed as secret. `ctrl+x` removes a site or a field; a saved one stays in view until the save, so that `ctrl+r` can put it back. An existing field keeps its name and whether it is secret.
- A value is typed or pasted. A paste of several lines is refused.
- **Another site** keeps the stored secrets. It decides where a password may go, so saving asks first, naming what is new: `Also fill github on https://gist.github.com? y/n`. A site is new unless the account has exactly that one. A new or changed command, and letting agents do more, ask for approval too.
- An `http` site that is not this machine is refused unless "allow http" is checked, which appears only then.
- A refusal is shown at its field and keeps what was typed. No refusal repeats a site, name, or value.
- `esc` asks before it discards a form in which anything was changed, and so does `ctrl+c`, the only key that quits from a form. While a save runs, `esc` cancels it.
- **Remove** (`d`) asks, naming the account and its sites. `y` removes.
- A question that the window cannot show whole takes no yes. The status line says `Window too small`, and `n` or `esc` declines; a larger window shows it all.
- Editing and removing apply only if the account is still the one that was shown. Otherwise they are refused, to be tried again.

An account saved or edited here has `created_via` `cli`. The rules of an edit, which are what is kept, what is removed, and what counts as a new site, are [those of design.md](design.md#editing-an-account), in one implementation that the extension is to use.

### From another password manager

When adding an account, `ctrl+t` on Username, Password, or TOTP secret also offers `From 1Password…` and `From Bitwarden…`, each where its command, `op` or `bw`, is installed. `enter` lists the manager's logins, typing filters them by name, username, and site, and `enter` fills the form with one: its name, made into one that no account has, its sites, and a command each for the username, password, and TOTP code it has. Nothing is saved until `ctrl+s`, which asks for the approval that a command takes. The values stay in the manager, so a password changed there is right here too. A site that would be refused if typed is left out, and the form says how many were. A manager that is locked is named with the command that unlocks it; run it, and start acred again. [design.md](design.md#choosing-an-item) says what is read, and when.

## Activity

The [record of activity](design.md#activity), newest first, with the time, client, operation, account name, site, fields, and result. `/` filters by what they say. [The title row](#the-title-row) says when it is read. As the window narrows, columns are left out, and the selected entry is shown whole below the list. A site is shown without its `https://`.

`enter` on a failed entry opens its account as it is, which has its setting for agents. Where the site was not one of the account's (`origin_not_allowed`), it opens the account's form with the site added, and where an agent had no account for the site, or was not permitted to save one, and no listed account is for the site, the form of a new account with the site.

## Import and restore

```text
 acred                                                     keychain  Chrome 159

 import  2/5 taken · agents deny  ~/Downloads/passwords.csv

   TAKE   NAME     USERNAME          SITE                          STATE
 ▎ [ ]    github   ann               https://github.com            different
   [x]    fresh    ann@example.com   https://fresh.example         new
   [x]    deploy   ann               https://deploy.example        new
          aws      ann               signin.aws.amazon.com         already here
          nas      admin                                           skipped

 github  ann · https://github.com
 differs: password and TOTP secret

                space take  ctrl+t agents  ctrl+s write  enter detail  esc back
```

`i` does what [`acred import`](design.md#import) and [`acred restore`](design.md#restoring) do, with the accounts of the file in a list to look through first. It asks for the path, on the computer that acred runs on, which over SSH is not the one you sit at; a leading `~` works. The file says which it is, and for a backup the passphrase is asked for next. What is compared, asked, written, and refused is as the commands have it.

| Key                                        | Does                                                                             |
| ------------------------------------------ | -------------------------------------------------------------------------------- |
| `j` `k` `↓` `↑` `gg` `G` `ctrl+d` `ctrl+u` | Move                                                                             |
| `space`                                    | Take an account, or leave it out                                                 |
| `ctrl+t`                                   | For an import, what agents may do with those it adds: `deny`, `confirm`, `allow` |
| `enter`                                    | All that is known of the account                                                 |
| `/`                                        | Filter by name, username, and site                                               |
| `ctrl+s`                                   | Ask once, such as `Add 40 accounts and change 2? y/n`, and write what is taken   |
| `?` `:`                                    | [Find an action](#finding-an-action)                                             |
| `esc`                                      | Stop the writing, close the detail, clear the filter, or else go back            |

- Each account is `different`, `new`, `already here`, or `skipped`, in that order. The new ones start as taken and the different ones as left; the others cannot be taken. Below the list, and in the detail, is which values differ, or why one is skipped, and never a value.
- An entry of another manager's file that is not a login is listed as skipped, and columns that are not read are named above the list. An `http` site that is not this machine is skipped, since only `acred import --allow-http` takes it.
- `agents` starts at `deny`. A restored account keeps its own setting. One with commands is marked `▲`, since they will run on this computer.
- A restore then takes the approvals that the command takes, such as for each command, before anything is written.
- An account that was changed since the list was made is left alone, and the line says so. As with the commands, an import stops there, and a restore writes none.
- `esc` while it writes stops after the account that is being written, and the line says how many were saved. The accounts are then read again.
- `esc` asks before it discards choices that were changed, and so do `q` and `ctrl+c`.
- After an import, the line says that the file still holds every password in the clear.

## Backup

`b` does what [`acred backup`](design.md#making-one) does. It asks for the path, takes the approval as [`tui.reveal`](#passwords-and-secret-fields) says, and then asks for the passphrase twice. Enter on an empty one has one made, which is shown until `y` says that you wrote it down; `c` copies it, [as a password is copied](#where-a-copy-goes). `?` there [lists the keys](#finding-an-action), `esc` among them, where the window has no room to name it. It runs only the copying: what leaves the passphrase takes its own key. Nothing is written before that. [Export](design.md#export) stays at the command line.

## Status

The checks of [`acred doctor`](design.md#doctor), with the same messages, codes, and fixes, wrapped to the window. They run after each read of the store, so opening Status reads nothing, and `R` runs them again.

## Handling secrets

- Bubble Tea writes everything typed, and everything drawn, to the file that `TEA_TRACE` names. acred removes that variable from its environment before it starts the TUI.
- A secret being typed is kept only by its form, which drops it when it is saved or discarded, and a shown one only by its view, until it hides. Go cannot promise that memory is wiped.
- A passphrase is drawn as eight bullets whatever its length, except one that acred made. It and what was read of a file are dropped when the view is left, by `esc`, by an error, or by the end. No view draws a value of a file.
- A shown value is on the screen for anything that reads the terminal, such as `tmux capture-pane`, a session recorder, or an agent that works the same pane. The TUI is on the alternate screen, so it does not stay in the scrollback.
- Text from accounts, pages, and errors is escaped before it is drawn, control and invisible format characters included, so that none can move the cursor, write to the clipboard, or pose as something else.
- The report that lets a terminal reopen the TUI after a restart (OSC 7577) names the program, its flags, and its directory, and nothing of what was on the screen.

## Changes to the contract

These are in `design.md`:

- **Clients.** Two new operations. `view` returns the username and what the metadata holds. `reveal` returns one value of one account. The TUI has a grant of its own, a person's, which has both. The grant of the other terminal commands has neither, so no command prints a stored secret. A password or secret further field takes what `tui.reveal` says, and is `not_permitted` without it. The extension gets the same two [by its own setting](design.md#showing-and-copying-in-the-popup), and the MCP server neither.
- **An account changes only as a whole**, apart from [adding a passkey](design.md#registering), its [setting for agents](design.md#what-agents-may-do-with-an-account), and [its name](design.md#renaming-an-account), and a stored secret cannot be pointed at a new site without supplying it again. In the TUI the second part becomes: without supplying it again, or answering the question that names the site. `account add` keeps the rule as it is.
- **Trust boundaries.** Until now nothing handed a stored secret back except into a page on an allowed site. A process that can run acred at a pseudo-terminal, such as an agent with a shell, can now work the TUI: read usernames, codes, and passwords, and let an account be filled on another site. `confirm` does not hold against it, since it can also set `tui.reveal` for itself. It could already fill into a browser of its own making and read the page, so this makes an existing way shorter rather than opening the first. An agent with the MCP server and no shell cannot work the TUI, but one that can run script in its browser can still read what is filled there ([trust boundaries](design.md#trust-boundaries)).
- **Interface.** `acred` without arguments at a terminal opens the TUI.
- **Configuration.** A new key, `tui.reveal`, with a flag and a variable, in the published schema too.
- **Deferred** no longer lists a client that shows stored secrets.

## Checked

Before any of it was built:

- On macOS 27.2.1 with the signed bundle, over SSH while the same user was logged in at the desktop: listing, a password fill into headless Chrome 159, and `account rm`, with a temporary account of made-up credentials in the Data Protection keychain. No prompt appeared.
- tmux 3.8, with an attached client in a pseudo-terminal: OSC 52 from a program in it does not reach the client under `set-clipboard external`, the default, or `off`. Under `on` it does, and stays in a buffer. `load-buffer -w` followed by `delete-buffer` reaches the client under all three and leaves no buffer. An empty `load-buffer -w` sends nothing, and one space is sent.
- `NSPasteboard` through purego without cgo, on a pasteboard of its own: text with the concealed type is written and read back, and a clear that compares `changeCount` spares a later copy.
- Bubble Tea 2.2.0 logs raw input when `TEA_TRACE` is set, by its source.

Not checked: the keychain over SSH with nobody logged in at the desktop, or with the screen locked; which terminals accept OSC 52; and whether the Touch ID dialog opens for a program inside tmux, whose server can be cut off from the desktop session. acred asks there as elsewhere; where it turns out not to open, `confirm` should refuse there too, as over SSH. A tmux server started locally and attached to over SSH keeps the local environment, so acred does not see the SSH session, and the dialog opens on the Mac's screen.
