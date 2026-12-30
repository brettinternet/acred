# acred design

acred is a local Go CLI that fills saved credentials and time-based one-time passwords (TOTP) in Chrome. A thin Model Context Protocol (MCP) server exposes the same actions to coding agents. Once an account is configured and the OS permits access, sign-in requires no browser extension, keyboard shortcut, or separate vault unlock.

Everything stays on the machine: secrets live in the operating system's secret store, the browser is reached over loopback, and acred talks to no network service.

## How it works

The agent drives navigation and form submission through its own browser tool, such as Chrome DevTools MCP or Playwright MCP, headed or headless. acred connects independently to the same browser over the Chrome DevTools Protocol (CDP). acred does not launch, wrap, or depend on any particular browser tool.

1. A developer registers an account alias, its allowed login origins, and credentials through the local CLI.
2. The agent opens the sign-in page and asks acred to fill a named account.
3. acred finds the tab, checks the page origin, and identifies the intended fields before retrieving and entering the credentials. The agent submits the form.
4. If prompted for a code, the agent requests a TOTP fill. acred checks the destination again, generates the code locally, and enters it. The agent submits and verifies the result.

Keeping each fill separate lets the agent handle redirects and multi-page forms without embedding site-specific login scripts in acred.

## Browser binding

The profile directory is the rendezvous. Whoever starts the browser passes `--user-data-dir=<dir>` and `--remote-debugging-port=0`, and the browser writes the chosen port and a per-launch GUID to `<dir>/DevToolsActivePort`. acred reads that file and connects to exactly that endpoint. It never scans ports and never falls back to another browser.

acred takes `<dir>` from `--user-data-dir`, then `ACRED_USER_DATA_DIR`, then the default `.acred/profile`. A relative path resolves against the working directory, which is how the browser tools resolve theirs. With the default, acred needs no flags and one checked-in configuration works unchanged in every checkout:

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

Playwright MCP has no flag for browser arguments, so the port goes in its configuration file:

```json
{
    "mcpServers": {
        "playwright": {
            "command": "bunx",
            "args": [
                "@playwright/mcp@latest",
                "--headless",
                "--user-data-dir=.acred/profile",
                "--config=playwright-mcp.json"
            ]
        }
    }
}
```

```json
{ "browser": { "launchOptions": { "args": ["--remote-debugging-port=0"] } } }
```

The default depends on the harness starting both servers in the workspace directory. Where it does not, or to keep the profile somewhere else, point the flag or the variable at the directory the browser tool uses. Any tool that can start a Chromium browser with those two flags, or attach to one started by hand, fits the same contract.

When acred uses the default it writes `.acred/.gitignore` so the profile cannot be committed. The profile holds live session cookies, so keep it out of build contexts and archives as well.

A browser can leave the port file behind when it exits. Because the browser rejects a WebSocket path with the wrong GUID, a stale file fails to connect instead of reaching another browser that later reused the port.

## Parallel workspaces

A workspace is a directory, and each one gets its own browser. Nothing is allocated or registered.

- Each Git worktree has its own `.acred/profile`, and therefore its own browser process, cookie jar, and debugging port. Removing the worktree removes the profile. A new worktree starts signed out, and signing it in is what acred is for.
- Accounts belong to the user, not the workspace. One registration serves every worktree.
- Development servers that use a different port or hostname per worktree are matched by loopback origin patterns, described under accounts.
- A TOTP code is accepted once, so two agents signing in to the same account in the same period would collide. acred hands each code to one caller: it claims the time step by exclusively creating a marker file in the user cache directory, and a caller that loses the claim, or finds the step about to expire, waits for the next one.
- Two agents started in the same directory share one profile, and the second browser fails to start on the profile lock. Give one of them its own directory.

## Tab selection

The account already says where it may be filled, so acred usually needs no tab identifier: it fills the one tab in the bound browser whose top-level origin is allowed for the account. Focus is never consulted.

If no tab matches, or more than one does, acred refuses and lists the candidates by CDP target ID, URL, and title. The caller then retries with an explicit target ID. CDP target IDs are the only identifier two CDP clients share. acred accepts either a page target or a tab target; the tab target stays stable across navigations.

Browser tools expose target IDs only indirectly, which is why the ID is the fallback and not the default. Chrome DevTools MCP reports the tab target through `get_tab_id` when started with `--experimentalInteropTools`, a hidden flag that may change. Playwright MCP can return the current page's target through a CDP session in `browser_run_code_unsafe`.

## Fill

One fill runs entirely inside a single isolated-world execution context, the mechanism extension content scripts use.

1. Attach to the target and create an isolated world in its main frame.
2. Read `self.origin` in that world and require it to match one of the account's origins.
3. Locate the fields in that world and hold handles to them.
4. Only then read the secret from the store.
5. Set each value through its handle with the native value setter, and dispatch `input` and `change`.

The browser destroys the context when the frame loads a new document, so a navigation at any point after step 1 makes the remaining calls fail. The secret can only reach the document whose origin was checked, and only the element that was chosen. Typing through `Input.insertText` was rejected because it targets whatever holds focus, which the page can move.

Page scripts cannot see or tamper with the isolated world, but they do see the resulting field values. The dispatched events are untrusted (`isTrusted` is false); the rare site that requires trusted input is out of scope.

## Field detection

acred fills only the main frame, including open shadow roots, and considers only visible, enabled inputs.

A login fill requires exactly one `input[type=password]` that is not `autocomplete="new-password"`, and fills the username into the text or email field that precedes it in the same form, if one is visible. With no password field and a single username or email candidate, it fills the username alone, which covers identifier-first flows. Passwords are only ever written to password inputs.

A TOTP fill requires one `autocomplete="one-time-code"` field, or failing that a single short numeric field whose name or label looks like a code, or a row of single-character boxes matching the code length.

Zero or several candidates is a refusal that reports what was found, never a guess. The result states which fields were filled so the agent knows which step it is on.

## Accounts and secrets

Each account is one item in the secret store holding its origins, username, password, and TOTP parameters. Policy and secret cannot drift apart, and there is no config file.

An origin is an exact serialized origin such as `https://github.com`. Two relaxations exist for local development:

- Hosts the browser itself pins to loopback, which are `localhost`, any name under `.localhost`, `127.0.0.0/8`, and `[::1]`, may use `http`, may use `*` as the port, and may begin with a `*.` label: `http://localhost:*`, `http://*.myapp.localhost:*`. Everything such a pattern matches is served from this machine. A loopback port can still be a tunnel, so name the port where that matters.
- Any other `http` origin, such as a custom development domain mapped in the hosts file, must be exact and registered with `--allow-http`, because nothing in the name says it stays on the machine. Custom domains served over `https` need nothing special.

An account changes only as a whole. Nothing edits origins in place, so a stored secret, a TOTP seed in particular, cannot be pointed at a new origin without supplying it again.

At the terminal, secrets are entered at a prompt without echo. TOTP accepts an `otpauth://` URI or a bare base32 secret.

## Interface

```
acred account add <alias> --origin <origin>... [--allow-http]
acred account list
acred account rm <alias>
acred fill login <alias> [--target <id>]
acred fill totp  <alias> [--target <id>]
acred mcp [--allow-account-changes]
```

`fill` and `mcp` accept `--user-data-dir`.

The MCP server exposes `fill_login`, `fill_totp`, and `list_accounts` (alias, origins, and whether TOTP is configured). By default it cannot create or change accounts.

Started with `--allow-account-changes`, it also exposes `save_account`, which creates or replaces a whole account from its arguments. This is for credentials the agent already holds, such as a seeded development login or an account it just signed up. The secrets then pass through the model and the harness logs, which is the one exception to the rule under trust boundaries, and the agent can overwrite any account, including one entered at the terminal.

Failures carry a stable code and the facts needed to recover: `browser_unavailable`, `no_matching_tab`, `ambiguous_tab`, `origin_not_allowed`, `no_field`, `ambiguous_field`, `navigated`, `unknown_account`, `no_totp`, `store_unavailable`, `store_denied`.

## Trust boundaries

- Fill only in the browser named by the resolved profile directory. Require an origin match and refuse to fill if the target tab or fields are ambiguous.
- Return status and actionable errors only. Keep passwords, TOTP seeds, and codes out of arguments, logs, and tool responses.
- Treat agents with browser debugging access as trusted. They can inspect populated fields and use authenticated sessions. The origin check guards against phishing, redirects, and mistakes; it does not contain an agent that has a shell and a debugger. Prefer dedicated, least-privileged test accounts.
- Filled values can reach the model through the browser tool even though acred never returns them. Usernames and TOTP codes appear in plaintext in page snapshots. A password appears as one bullet per character in Chrome DevTools MCP, which reads the accessibility tree, and in plaintext in Playwright MCP, which reads live values. Login request bodies are readable through network inspection. The fill result tells the agent to submit without taking a snapshot first. The remaining exposure is accepted for the first version.
- Any local process can attach to a debugging port. The dedicated profile limits exposure to the sessions signed in there.
- acred never emits a TOTP seed, only codes.

## Platforms

Any Chromium-based browser that honors the two flags fits, on any operating system; only Chrome has been tested. Firefox and Safari do not speak CDP, and the Firefox and WebKit builds Playwright drives use a private protocol that a second client cannot join, so they are out of scope.

The secret store is the only operating-system-specific code.

| System  | Store                                   | Access by other processes of the same user |
| ------- | --------------------------------------- | ------------------------------------------ |
| macOS   | login Keychain                          | Prompts, because access is bound to acred  |
| Linux   | Secret Service (GNOME Keyring, KWallet) | Allowed while the keyring is unlocked      |
| Windows | Credential Manager                      | Allowed                                    |

macOS and Linux are release targets. Linux needs a running keyring, which headless machines usually lack. Windows needs its backend and a release target, and nothing else.

On macOS, acred calls Security.framework in process and never shells out to `/usr/bin/security`, which would put secrets in arguments and bind the item's access list to Apple's tool instead of acred. Go's linker ad-hoc signs binaries, which pins Keychain access to one build's hash and prompts again after every upgrade, so release and development builds must be signed with a Developer ID identity.

## Cryptography

acred performs no asymmetric cryptography. These classical constraints are imposed from outside and accepted:

- TOTP is HMAC-SHA1 with most issuers (RFC 6238). acred honors SHA-256 and SHA-512 when the `otpauth://` URI asks for them.
- A command-line tool can only use the legacy file-based login keychain, which third-party analyses describe as 3DES-CBC under a PBKDF2-SHA1 key. The AES-256-GCM Data Protection keychain requires an app bundle with a provisioning profile. FileVault is the at-rest protection that matters for a stolen disk.
- The Linux and Windows stores choose their own ciphers, which have not been reviewed.

## Implementation

Go, built with `CGO_ENABLED=0`, with the official `modelcontextprotocol/go-sdk` over stdio and TOTP from the standard library. Security.framework is reached without cgo so that every release archive still cross-compiles. The CDP client is a small hand-written one over a WebSocket library: acred needs about a dozen methods, and a general automation library would want to own the browser and could log protocol traffic that contains secrets.

```
cmd/acred        process entry point
internal/cli     commands, flags, output, and the mcp subcommand
internal/vault   secret store, one file per operating system
internal/cdp     endpoint discovery and the CDP client
internal/fill    tab selection, origin match, field detection, fill
internal/totp    code generation and single issue
```

## First milestone

Demonstrate a two-step login in a test application using the CLI and MCP, driven once by Chrome DevTools MCP and once by headless Playwright MCP. The test application serves a password page and a TOTP page on one loopback port and an unapproved origin on another. Verify that:

- a redirect to the unapproved origin stops the fill, including a navigation that lands between the origin check and the fill;
- two worktrees of one repository, using the same checked-in configuration, each fill only their own browser, and a stale port file is refused;
- two concurrent TOTP fills for one account receive different codes;
- two tabs on the same origin are refused without a target ID and filled correctly with one.

## Verified

Checked against Chrome 159, chrome-devtools-mcp 1.17.0, and Playwright MCP 0.0.88, each launching headless Chrome itself:

- Both tools resolve `.acred/profile` against their working directory and, given `--remote-debugging-port=0`, write `DevToolsActivePort` there. A second client connects alongside the tool. A wrong or missing GUID is rejected.
- A page at `http://app.localhost:<port>` loads without a hosts entry and reports that origin.
- A tab target ID from `get_tab_id`, and a page target ID from Playwright's `browser_run_code_unsafe`, each resolve to the right page from a second client. The tab target survives a cross-origin navigation.
- An isolated-world context and its element handles fail with "Cannot find context" after both cross-origin and same-origin navigations.
- Values set from the isolated world reach page listeners. Both tools keep working afterward, see the filled values as described under trust boundaries, and Playwright submits the form.

Not verified: the Keychain cipher claim, which rests on third-party sources; the Linux and Windows stores; browsers other than Chrome; and Playwright's bundled Chromium.

## Deferred

Forms inside cross-origin iframes or closed shadow roots, passkeys, an explicit CDP endpoint in place of a profile directory, finding an ephemeral browser by process ancestry, a secret store for headless Linux, and redacting filled values from browser tool responses.
