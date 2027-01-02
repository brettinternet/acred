<p align="center">
  <img width="128" src="docs/app-icon.png" alt="acred app icon" style="padding:0.5rem;">
</p>

<h1 align="center">acred</h1>

[![CI](https://github.com/brettinternet/acred/actions/workflows/ci.yaml/badge.svg)](https://github.com/brettinternet/acred/actions/workflows/ci.yaml)

`acred` is autofill for coding agents. The agent asks, acred fills the login from your OS secret
store, and the agent gets back "signed in" instead of your password.

It fills usernames, passwords, and TOTP codes in Chrome, only on the sites each account allows. There
is no cloud service or vault to unlock.

![One fill signs in with a password and a code, and another refuses a look-alike site](docs/demo.gif)

## How it works

The agent and acred connect to the same browser. acred passes secrets from the store to the page, not to
the agent:

```mermaid
flowchart LR
    agent["Coding agent"] -->|"open, click, read"| tool["Browser tool<br/>(MCP)"]
    agent -->|"fill"| acred
    you["You"] -->|"account add, fill"| acred
    tool --> chrome["Chrome"]
    acred ==>|"password, code"| chrome
    acred <-->|"secrets"| store[("Keychain, keyring,<br/>or encrypted files")]
```

One `fill` signs in, page by page:

```mermaid
sequenceDiagram
    participant G as Agent
    participant C as Chrome
    participant A as acred
    participant S as Secret store
    G->>C: open github.com/login
    G->>A: fill
    loop each page: password, then code
        A->>C: check the site, find the fields
        Note over C,A: wrong site: read no secret
        A->>S: read the secret
        A->>C: fill and submit
    end
    A-->>G: what was filled, not the values
    G->>C: continue, signed in
```

## Install

macOS or Linux, arm64 or amd64:

```sh
brew install brettinternet/tap/acred
# or
mise use -g github:brettinternet/acred@latest
```

On Linux, acred needs a Secret Service keyring such as GNOME Keyring, or the
[file store](#machines-without-a-keyring). To build from source, see
[development](docs/development.md#setup); on macOS an unsigned build cannot open the keychain and needs
the file store.

## Quickstart

To try it first on a site that acred serves itself, run the [sign-in example](examples/sign-in). All
[examples](examples) use a store, key, and browser profile of their own.

Save an account. The password and TOTP secret are not echoed:

```console
$ acred account add
Site: github.com
Name [github.com]: github
Username (empty to skip): ann@example.com
Password (empty to skip):
TOTP secret or otpauth URI (empty to skip):
Saved account "github" for https://github.com with username, password, totp
```

Start a browser for acred to fill, and open the sign-in page in it:

```sh
google-chrome --user-data-dir=.acred/profile --remote-debugging-port=0                             # Linux
open -na 'Google Chrome' --args --user-data-dir="$PWD/.acred/profile" --remote-debugging-port=0    # macOS
```

Then, from the same directory:

```sh
acred fill                                    # sign in, through every page that asks
acred fill github                             # the same, naming the account
acred fill github --only password --submit    # confirm the password
acred doctor                                  # what is wrong with the store or browser, and the fix
acred activity                                # recent sign-ins, refusals, and changes
acred                                         # terminal UI: f signs in, enter shows values, e edits
acred account list                            # saved accounts and usernames, without their secrets
acred account edit github --name work         # rename it, without entering its secrets again
acred account edit github --agents confirm    # ask you before an agent signs in with it
acred account rm github                       # remove one, after asking
acred backup accounts.acred                   # every account, in one encrypted file
acred restore accounts.acred                  # bring them back, here or on another machine
acred import passwords.csv                    # add the logins another password manager exported
acred export accounts.json                    # leave: every account, not encrypted
```

`--help` on any command lists the rest.

In the terminal UI, `f` on an account with no tab open, or none with a sign-in form, [opens its page](docs/design.md#opening-the-page) and signs
in. The page is the path you give with a site, such as `https://github.com/login`, in the form or with `acred account edit <name> --page <url>`. The account is filled on the whole site, whatever the path. `a`, `e`, and `d` add, edit, and remove accounts. An edit keeps what you do not
touch, and asks before a kept password may be filled on a new site. `enter` opens an account to show or copy its values, and `u`, `p`, and `t` copy its username, password, and TOTP code from the list. Over SSH and in tmux, a copy goes to
the clipboard of the computer you sit at. `2` lists [recent activity](docs/design.md#activity), where
`enter` on a refusal opens what fixes it. A password takes Touch ID, which there is none of over SSH:
start `acred tui --reveal allow` there ([showing and copying](docs/design.md#showing-and-copying)).
`i` imports another manager's export or restores a backup, with the accounts in a list to choose from
before anything is written, and `b` makes a backup ([terminal UI](docs/tui.md#import-and-restore)).

## Agents

To see it work as it is, run an example with [Chrome DevTools MCP](examples/agent-devtools),
[Playwright MCP](examples/agent-playwright), or an agent that [saves accounts](examples/agent-save).

Give the agent a browser tool and acred, bound to the same profile. This configuration works unchanged
in every checkout and worktree, each with its own browser:

```json
{
    "mcpServers": {
        "chrome-devtools": {
            "command": "bunx",
            "args": [
                "chrome-devtools-mcp@latest",
                "--userDataDir=.acred/profile",
                "--chromeArg=--remote-debugging-port=0"
            ]
        },
        "acred": { "command": "acred", "args": ["mcp"] }
    }
}
```

For Playwright MCP, use this server in place of `chrome-devtools`:

```json
"playwright": {
    "command": "bunx",
    "args": ["@playwright/mcp@latest", "--user-data-dir=.acred/profile", "--config=playwright-mcp.json"]
}
```

and save this as `playwright-mcp.json`:

```json
{ "browser": { "launchOptions": { "args": ["--remote-debugging-port=0"] } } }
```

The agent opens the page and calls `fill`. It learns what happened, not what was typed:

```json
{
    "alias": "github",
    "target": "79EFFBAEE23E65CE3784E8EC37A63A2C",
    "origin": "https://github.com",
    "filled": ["username", "password", "totp"],
    "submitted": true,
    "steps": 2,
    "ended": "done"
}
```

On any other site it gets a refusal it can act on:

```json
{
    "error": {
        "code": "no_matching_account",
        "message": "no saved account may be filled on the tab",
        "details": {
            "candidates": [
                { "id": "79EFFBAEE23E65CE3784E8EC37A63A2C", "url": "https://github-login.example/" }
            ]
        }
    }
}
```

Its only other tool by default is `list_accounts`, and no tool reads a secret back:

```json
{
    "accounts": [
        {
            "alias": "github",
            "origins": ["https://github.com"],
            "fields": ["username", "password", "totp"],
            "created_via": "cli"
        }
    ]
}
```

An agent that can run script in the page or has a shell can still get the password, so prefer dedicated
test accounts. See [trust boundaries](docs/design.md#trust-boundaries).

### Choose which accounts agents use

Agents, meaning `acred mcp` and `acred fill`, may use every account unless you say otherwise:

```sh
acred account edit bank --agents deny       # agents are not told of it, and are refused
acred account edit work --agents confirm    # you approve each fill, with Touch ID or your password
```

The popup and the terminal UI are not affected. Approving a fill needs macOS; elsewhere, and over SSH,
`confirm` refuses agents. This guards against mistakes and a misled agent, not against one with a shell or
one that debugs the browser. See
[what agents may do with an account](docs/design.md#what-agents-may-do-with-an-account).

To limit a project's acred server to that project's accounts, add `"--account", "shop-*"` to its `args`.
This guards against mistakes, and does not contain the agent: one with a shell gets around it, and so does
one that debugs a browser with the acred extension, by working the extension's popup as a person
([which accounts a server uses](docs/design.md#which-accounts-a-server-uses)).

Several agents can also [share one browser](docs/design.md#workspaces-and-shared-sessions). Those signing
in to one account at once [take turns for a code](docs/design.md#totp-queue), since a site accepts each
code once.

### Let an agent save accounts

By default an agent can only list and fill. This lets it save the accounts it creates in local
applications, and nothing else:

```json
{ "command": "acred", "args": ["mcp", "--allow-save", "http://localhost:*"] }
```

Secrets saved this way pass through the model, except a password made with `generate_password`. See
[account changes over MCP](docs/design.md#account-changes-over-mcp).

## Register a test user

Save an account with a generated password, which is not printed, and fill the sign-up form:

```sh
acred account add dev-user --site 'http://localhost:*' --generate-password
acred fill dev-user --only username,new-password --submit
```

See [registration](docs/design.md#registration).

## Passkeys

Sign in yourself, then run this, press the site's button for adding a passkey, and run it again:

```sh
acred fill github --only new-passkey
```

acred makes the private key and keeps it; the browser never has it, and a
[backup](#back-up-your-accounts) holds it too. It tells the site that a user was
present, and verified where the site requires it, though nobody is there at that moment: adding the
passkey is your consent. It tells the site that the passkey can be backed up, not that it is, so a
site that accepts only passkeys that stay on a device may refuse it. It uses ML-DSA where the site
offers it; other algorithms are classical, and the result says so.

To sign in with it, run this, press the site's passkey button, and run it again:

```sh
acred fill github --only passkey
```

See [passkeys](docs/design.md#passkeys).

## Fill your everyday browser

A browser with no debugging port takes the [acred extension](docs/design.md#browser-extension). Releases
do not include it: build it from a checkout and load `bin/extension` unpacked. Its button lists the accounts for the page and
fills the one you choose; below them are your other accounts, which open and never fill the page you are on. An opened account has "Open and sign in", which opens its page in a new tab, and on a site you have not allowed "Open site", which leaves the sign-in to you. `Alt+Shift+F`, or "Sign in with acred" in the right-click menu of an input,
fills the only one, and opens that list otherwise. On a sign-up or change-password page,
or a form that asks for more than the account has, it fills what it can and leaves you to submit. For `acred` and agents to fill there
too, check "Allow agents on this site" in the popup. A sign-in form in a
[frame of another site](docs/design.md#frames) is filled when the account has that site and the page's, and here only
once you have allowed both. With
[`extension.fill: confirm`](docs/design.md#asking-before-a-fill) it asks before each sign-in you start there, and refuses where it cannot ask, as on Linux.
It also shows, adds, edits, and removes accounts, reads the TOTP QR code that a site shows
where the browser can, and you confirm changes with Touch ID
or your password (by default, and macOS only; see [`extension.save`](docs/design.md#changing-accounts)).
"Generate" in the form of a new account and "Change password" in an account's view make a password, save it, and
[fill it into the page's form](docs/design.md#signing-up-and-changing-a-password), which you submit.
An account's view shows and copies its password, secret fields, and TOTP code, each after the same
confirmation (see [`extension.reveal`](docs/design.md#showing-and-copying-in-the-popup)).
There and in the terminal UI, an account also keeps its
[last five passwords](docs/design.md#previous-passwords), for a site that did not take a new one:

```sh
mise exec -- task extension:build && acred extension install
acred fill --extension chrome
```

## Fill other fields

Name each one as the page names its input; `--field` values show in listings, and `--secret-field` asks for the value without showing it:

```sh
acred account add aws --site signin.aws.amazon.com --field account=123456789012 --secret-field pin
```

See [further fields](docs/design.md#further-fields).

## Use your password manager

Any field can be a command that runs when it is filled. The value stays in your manager, which syncs as
before, and acred holds the sites, the commands, and, if you like, the token that opens the manager:

```sh
acred token add op-work   # asks for the service account token, which then needs no variable
acred account add github --site github.com \
  --token OP_SERVICE_ACCOUNT_TOKEN=op-work \
  --username-command 'op read op://dev/github/username' \
  --password-command 'op read op://dev/github/password' \
  --totp-command 'op read "op://dev/github/one-time password?attribute=otp"'
acred account check github   # did each command give a value? none is shown
```

With `op` or `bw` installed, the [terminal UI](docs/tui.md#from-another-password-manager) writes these
commands for you: add an account with `a`, press `ctrl+t` on a value until it says `From 1Password…` or
`From Bitwarden…`, and choose the login from the list.

Saving a token or a command takes your approval. The token goes only to the commands of the accounts
that name it, and the macOS keychain keeps the stored token from other processes, which the other
stores do not. An agent with a shell can still get it, so give it a vault or service account that holds only what agents
may use. See [tokens](docs/design.md#tokens) and [other credential managers](docs/design.md#other-credential-managers).

## Machines without a keyring

CI runners, containers, and SSH-only servers can keep accounts in encrypted files. acred never picks
this store by itself:

```sh
(umask 077; openssl rand -base64 32 > ~/.acred-key)
export ACRED_STORE=file ACRED_STORE_KEY_FILE="$HOME/.acred-key"
acred account add
```

The accounts are only as protected as the key file, so deliver it apart from the data, for example as
a CI or container secret. See [file store](docs/design.md#file-store).

## Bring your accounts over

`acred import <file>` reads the export of another password manager, lists what it would add, change,
and leave out, and asks before it writes. Imported accounts are `deny` for agents until you allow
them (`--agents allow`, or `acred account edit <name> --agents allow` for one). In the
[terminal UI](docs/tui.md#import-and-restore), `i` does the same with a list to choose from. In the
[extension's settings](docs/design.md#importing-in-the-extension), "Import accounts…" adds the logins
that are not here yet, after one approval, and changes nothing.

| From            | Export                                                                             |
| --------------- | ---------------------------------------------------------------------------------- |
| Chrome, Brave   | Password manager → Settings → Export passwords                                     |
| Edge            | Passwords → Export passwords                                                       |
| Firefox         | `about:logins` → ⋯ menu → Export Passwords                                         |
| Apple Passwords | File → Export All Passwords to File                                                |
| LastPass        | Extension → Account → Fix a problem yourself → Export vault items                  |
| KeePassXC       | Database → Export → CSV File                                                       |
| Bitwarden       | Tools → Export vault → `.json`, or `acred import <(bw export --format json --raw)` |
| Vaultwarden     | The same, in its web vault                                                         |
| 1Password       | Desktop app → File → Export → your account → 1PUX                                  |

The export holds every password in the clear. Delete it once you have imported it. See
[import](docs/design.md#import).

## Back up your accounts

Make a backup. Accounts in the macOS keychain are marked for this device only and do not move to another
Mac, so a lost Mac loses every generated password and TOTP secret:

```sh
acred backup accounts.acred     # every account, sealed with a passphrase
acred restore accounts.acred    # try it: every account is the same, and nothing changes
```

The file holds passwords, TOTP secrets, and passkeys, and is as safe as its passphrase. It holds no
token; save those again with `acred token add`. Try it after
making it, since a passphrase mistyped the same way twice cannot be noticed. To move to another machine,
copy the file there and restore it; restoring asks before it replaces an account or saves a command. See
[backup](docs/design.md#backup).

## Leave

`acred export accounts.json` writes every account in the format of a Bitwarden export, which Bitwarden,
Vaultwarden, and KeePassXC import. **The file is not encrypted**: anyone who can read it has
every password and TOTP secret in it. acred warns, takes the approval that showing a password takes, and
lists what the file cannot hold, such as passkeys, values that commands print, and site patterns. Delete
the file once you have imported it; to keep a copy, [back up](#back-up-your-accounts) instead.
Bitwarden fills each site on its own host alone; another manager may fill wider than acred does,
KeePassXC on subdomains and other ports. See
[export](docs/design.md#export).

## Choose the sites

| `--site`                          | Fills on                                          |
| --------------------------------- | ------------------------------------------------- |
| `github.com`                      | `https://github.com`, and for you all of the site |
| `localhost:3000`                  | `http://localhost:3000`                           |
| `'http://localhost:*'`            | any local port, for a dev server in each worktree |
| `'https://*.preview.example.com'` | every preview deployment under that host          |

An account saved on `github.com` is offered to you on `gist.github.com` too. Agents stay on the exact
sites: on another host of the website, acred asks you first, where it can, and refuses otherwise.

```sh
acred account edit github --site github.com --match host            # only github.com, for you too
acred account edit github --site github.com --match website-agents  # agents anywhere on github.com
```

See [one account across a website](docs/design.md#one-account-across-a-website).

## Configuration

Flags and variables cover everything. To make a browser or secret store the default everywhere, name it in
`~/.config/acred/config.yaml`:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/brettinternet/acred/main/schema/config.schema.json
browser:
    cdp-endpoint: http://127.0.0.1:9222 # or user-data-dir, or extension
```

See [configuration](docs/design.md#configuration).

## Docs

- [Design](docs/design.md): field detection, failure codes, trust boundaries, platforms
- [Development](docs/development.md): build, test, release, and [record the demo](docs/development.md#demo)
- [Privacy policy](docs/privacy.md) of the browser extension
