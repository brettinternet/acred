# acred

[![CI](https://github.com/brettinternet/acred/actions/workflows/ci.yaml/badge.svg)](https://github.com/brettinternet/acred/actions/workflows/ci.yaml)

Local Go CLI and thin MCP server that fills saved credentials and time-based one-time passwords
(TOTP) in Chrome over the Chrome DevTools Protocol (CDP), without a browser extension, keyboard
shortcut, or separate vault unlock.

**Status:** in development. `acred account`, `acred fill`, and `acred mcp` are wired up, including
[credential manager commands](docs/design.md#other-credential-managers) in place of stored values.
Linux stores accounts through the Secret Service, tested only with GNOME Keyring. macOS uses the Data
Protection keychain, which works only from a signed `acred.app` and has not yet been run against a live
keychain; unsigned macOS builds report `store_unavailable`. See
[development](docs/development.md#setup) for building the signed app.

See [docs/design.md](docs/design.md) for the architecture, trust boundaries, and first milestone.

## Install

macOS or Linux, arm64 or amd64:

```sh
brew install brettinternet/tap/acred                      # Homebrew (after first release)
mise use -g github:brettinternet/acred@latest             # mise (pin with @0.1.0)
mise trust && mise exec -- task init && task cli:build    # from source → bin/acred
```

## MCP

`acred mcp [--user-data-dir <dir>]` serves `list_accounts`, `fill_login`, and `fill_totp` over stdio:

```json
{ "mcpServers": { "acred": { "command": "acred", "args": ["mcp"] } } }
```

By default the server cannot create or change accounts. `--allow-save <pattern>` adds `save_account`,
for accounts whose every origin matches a pattern; `--allow-save-alias <glob>` also limits the alias,
and `--allow-overwrite` lets it replace accounts added at the terminal. Secrets saved this way pass
through the model and harness logs. See
[account changes over MCP](docs/design.md#account-changes-over-mcp).

```json
{
    "mcpServers": {
        "acred": { "command": "acred", "args": ["mcp", "--allow-save", "http://localhost:*"] }
    }
}
```

See [browser binding](docs/design.md#browser-binding) for pointing a browser tool at the same profile.

## Documentation

- [Design](docs/design.md)
- [Development and releases](docs/development.md)
