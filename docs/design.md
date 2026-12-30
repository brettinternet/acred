# acred design

acred is a local Go CLI that fills saved credentials and time-based one-time passwords (TOTP) in Chrome. A thin Model Context Protocol (MCP) server exposes the same actions to coding agents. Once an account is configured and the OS permits access, sign-in requires no browser extension, keyboard shortcut, or separate vault unlock.

Everything stays on the machine: secrets live in the macOS Keychain, the browser is reached over loopback, and acred talks to no network service.

## How it works

The agent drives navigation and form submission through its own browser tool, such as Chrome DevTools MCP. acred connects independently to the same browser over the Chrome DevTools Protocol (CDP). acred does not launch, wrap, or depend on any particular browser tool.

1. A developer registers an account alias, its allowed login origins, and credentials through the local CLI.
2. The agent opens the sign-in page and asks acred to fill a named account.
3. acred finds the tab, checks the page origin, and identifies the intended fields before retrieving and entering the credentials. The agent submits the form.
4. If prompted for a code, the agent requests a TOTP fill. acred checks the destination again, generates the code locally, and enters it. The agent submits and verifies the result.

Keeping each fill separate lets the agent handle redirects and multi-page forms without embedding site-specific login scripts in acred.

## Browser binding

The profile directory is the rendezvous. Whoever starts Chrome passes `--user-data-dir=<dir>` and `--remote-debugging-port=0`, and Chrome writes the chosen port and a per-launch browser GUID to `<dir>/DevToolsActivePort`. acred is given the same `<dir>` and connects to exactly that endpoint.

acred has no default browser and never scans ports. A workspace is whatever configuration names one profile directory for both the browser tool and acred, so two workspaces cannot reach each other's tabs. Chrome can leave the port file behind when it exits. Because Chrome rejects a WebSocket path with the wrong GUID, a stale file fails to connect instead of reaching another browser that later reused the port.

```json
{
    "mcpServers": {
        "chrome-devtools": {
            "command": "bunx",
            "args": [
                "chrome-devtools-mcp@latest",
                "--userDataDir=/path/to/profile",
                "--chromeArg=--remote-debugging-port=0"
            ]
        },
        "acred": { "command": "acred", "args": ["mcp", "--user-data-dir=/path/to/profile"] }
    }
}
```

Any tool that can start Chromium with those two flags, or attach to one started by hand, fits the same contract.

## Tab selection

The account already says where it may be filled, so acred usually needs no tab identifier: it fills the one tab in the bound browser whose top-level origin is allowed for the account. Focus is never consulted.

If no tab matches, or more than one does, acred refuses and lists the candidates by CDP target ID, URL, and title. The caller then retries with an explicit target ID. CDP target IDs are the only identifier two CDP clients share. acred accepts either a page target or a tab target; the tab target stays stable across navigations. Chrome DevTools MCP reports it through `get_tab_id` when started with `--experimentalInteropTools`, a hidden flag that may change, which is why it is the fallback and not the default.

## Fill

One fill runs entirely inside a single isolated-world execution context, the mechanism extension content scripts use.

1. Attach to the target and create an isolated world in its main frame.
2. Read `self.origin` in that world and require an exact match with one of the account's origins.
3. Locate the fields in that world and hold handles to them.
4. Only then read the secret from the Keychain.
5. Set each value through its handle with the native value setter, and dispatch `input` and `change`.

Chrome destroys the context when the frame loads a new document, so a navigation at any point after step 1 makes the remaining calls fail. The secret can only reach the document whose origin was checked, and only the element that was chosen. Typing through `Input.insertText` was rejected because it targets whatever holds focus, which the page can move.

Page scripts cannot see or tamper with the isolated world, but they do see the resulting field values. The dispatched events are untrusted (`isTrusted` is false); the rare site that requires trusted input is out of scope.

## Field detection

acred fills only the main frame, including open shadow roots, and considers only visible, enabled inputs.

A login fill requires exactly one `input[type=password]` that is not `autocomplete="new-password"`, and fills the username into the text or email field that precedes it in the same form, if one is visible. With no password field and a single username or email candidate, it fills the username alone, which covers identifier-first flows. Passwords are only ever written to password inputs.

A TOTP fill requires one `autocomplete="one-time-code"` field, or failing that a single short numeric field whose name or label looks like a code, or a row of single-character boxes matching the code length. If the current code is about to expire, acred waits for the next one.

Zero or several candidates is a refusal that reports what was found, never a guess. The result states which fields were filled so the agent knows which step it is on.

## Accounts and secrets

Each account is one Keychain generic-password item holding its origins, username, password, and TOTP parameters. Policy and secret cannot drift apart, and there is no config file. Origins are exact serialized origins; `http` is allowed only for loopback hosts.

acred calls Security.framework in process and never shells out to `/usr/bin/security`, which would put secrets in arguments and bind the item's access list to Apple's tool instead of acred. Go's linker ad-hoc signs binaries, which pins Keychain access to one build's hash and prompts again after every rebuild, so every build, including development builds, is signed with a Developer ID identity.

Secrets are entered at a terminal prompt without echo. TOTP accepts an `otpauth://` URI or a bare base32 secret.

## Interface

```
acred account add <alias> --origin <origin>...
acred account list
acred account rm <alias>
acred fill login <alias> --user-data-dir <dir> [--target <id>]
acred fill totp  <alias> --user-data-dir <dir> [--target <id>]
acred mcp --user-data-dir <dir>
```

The MCP server exposes `fill_login`, `fill_totp`, and `list_accounts` (alias, origins, and whether TOTP is configured). It cannot create or change accounts.

Failures carry a stable code and the facts needed to recover: `browser_unavailable`, `no_matching_tab`, `ambiguous_tab`, `origin_not_allowed`, `no_field`, `ambiguous_field`, `navigated`, `unknown_account`, `no_totp`, `keychain_denied`.

## Trust boundaries

- Fill only in the browser named by the configured profile directory. Require an exact origin match and refuse to fill if the target tab or fields are ambiguous.
- Return status and actionable errors only. Keep passwords, TOTP seeds, and codes out of arguments, logs, and tool responses.
- Treat agents with browser debugging access as trusted. They can inspect populated fields and use authenticated sessions. The origin check guards against phishing, redirects, and mistakes; it does not contain an agent that has a shell and a debugger. Prefer dedicated, least-privileged test accounts.
- Filled values can reach the model through the browser tool even though acred never returns them. A filled TOTP code appears in plaintext in accessibility snapshots, a password appears as one bullet per character, and login request bodies are readable through network inspection. This is accepted for the first version.
- Any local process can attach to a debugging port. The dedicated profile limits exposure to the sessions signed in there.
- TOTP seeds never leave acred. Only codes do.

## Cryptography

acred performs no asymmetric cryptography. Two classical constraints are imposed from outside and accepted:

- TOTP is HMAC-SHA1 with most issuers (RFC 6238). acred honors SHA-256 and SHA-512 when the `otpauth://` URI asks for them.
- A command-line tool can only use the legacy file-based login keychain, which third-party analyses describe as 3DES-CBC under a PBKDF2-SHA1 key. The AES-256-GCM Data Protection keychain requires an app bundle with a provisioning profile. FileVault is the at-rest protection that matters for a stolen disk.

## Implementation

Go, with the official `modelcontextprotocol/go-sdk` over stdio and TOTP from the standard library. The CDP client is a small hand-written one over a WebSocket library: acred needs about a dozen methods, and a general automation library would want to own the browser and could log protocol traffic that contains secrets.

```
cmd/acred        CLI and the mcp subcommand
internal/vault   Keychain items
internal/cdp     endpoint discovery and the CDP client
internal/fill    tab selection, origin check, field detection, fill
internal/totp    code generation
```

## First milestone

Demonstrate a two-step login in a test application using both the CLI and MCP. The test application serves a password page and a TOTP page on one loopback port and an unapproved origin on another. Verify that:

- a redirect to the unapproved origin stops the fill, including a navigation that lands between the origin check and the fill;
- two profile directories never reach each other's tabs, and a stale port file is refused;
- two tabs on the same origin are refused without a target ID and filled correctly with one.

## Verified

Checked against Chrome 159 and chrome-devtools-mcp 1.17.0:

- Chrome started by chrome-devtools-mcp with `--chromeArg=--remote-debugging-port=0` writes `DevToolsActivePort`, and a second client connects alongside it. A wrong or missing GUID is rejected.
- A tab target ID from `get_tab_id` resolves to its page from a second client and survives a cross-origin navigation.
- An isolated-world context and its element handles fail with "Cannot find context" after both cross-origin and same-origin navigations.
- Values set from the isolated world reach page listeners, and the accessibility tree exposes them as described under trust boundaries.

Not verified: the Keychain cipher claim, which rests on third-party sources, and the equivalent Playwright MCP configuration.

## Deferred

Forms inside cross-origin iframes or closed shadow roots, wildcard ports for loopback origins, passkeys, secret stores other than the macOS Keychain, and redacting filled values from browser tool responses.
