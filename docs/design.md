# acred design

acred is a local Go CLI that fills saved credentials and time-based one-time passwords (TOTP) in Chrome. A thin Model Context Protocol (MCP) server exposes the same actions to coding agents. Once an account is configured and the OS permits access, sign-in requires no browser extension, keyboard shortcut, or separate vault unlock.

## How it works

The agent drives navigation and form submission through Chrome DevTools MCP. acred connects independently to the same browser over the Chrome DevTools Protocol (CDP). Both clients use a dedicated browser profile for each agent workspace.

1. A developer registers an account alias, its allowed login origins, and credentials through the local CLI. The first version uses macOS Keychain for secrets.
2. The agent opens the sign-in page and asks acred to fill a named account in a specific tab.
3. acred checks the page origin and identifies the intended fields before retrieving and entering the credentials. The agent submits the form.
4. If prompted for a code, the agent requests a TOTP fill. acred checks the destination again, generates the code locally, and enters it. The agent submits and verifies the result.

Keeping each fill separate lets the agent handle redirects and multi-page forms without embedding site-specific login scripts in acred.

## Trust boundaries

- Bind each workspace to a configured local browser. Require an exact origin match and refuse to fill if the target tab or fields are ambiguous.
- Return status and actionable errors only. Keep passwords, TOTP seeds, and codes out of arguments, logs, and tool responses.
- Treat agents with browser debugging access as trusted. They can inspect populated fields and use authenticated sessions. Prefer dedicated, least-privileged test accounts.

## First milestone

Demonstrate a two-step login in a test application using both the CLI and MCP. Verify that a redirect to an unapproved origin stops the fill and that concurrent workspaces cannot accidentally fill each other’s tabs.

The main design question is how to identify the same tab reliably across two CDP clients without relying on whichever tab has focus.
