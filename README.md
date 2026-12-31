# acred

[![CI](https://github.com/brettinternet/acred/actions/workflows/ci.yaml/badge.svg)](https://github.com/brettinternet/acred/actions/workflows/ci.yaml)

Local Go CLI and thin MCP server that fills saved credentials and time-based one-time passwords
(TOTP) in Chrome over the Chrome DevTools Protocol (CDP), without a browser extension, keyboard
shortcut, or separate vault unlock.

**Status:** in development. `acred account`, `acred doctor`, `acred fill`, and `acred mcp` are wired up, including
[credential manager commands](docs/design.md#other-credential-managers) in place of stored values.
Linux stores accounts through the Secret Service, tested only with GNOME Keyring. macOS uses the Data
Protection keychain, which works only from a signed `acred.app`; unsigned macOS builds report
`store_unavailable`. See [development](docs/development.md#setup) for building the signed app.

`acred doctor` reports whether the secret store and browser are usable, and how to fix what is not.

See [docs/design.md](docs/design.md) for the architecture, trust boundaries, and first milestone.

## Install

macOS or Linux, arm64 or amd64:

```sh
brew install brettinternet/tap/acred                      # Homebrew (after first release)
mise use -g github:brettinternet/acred@latest             # mise (pin with @0.1.0)
mise trust && mise exec -- task init && task cli:build    # from source → bin/acred
```

## Usage

```sh
acred account add                                      # asks for the site, alias, and values
acred fill                                             # sign in on the one tab that fits a saved account
acred fill github                                      # the same, naming the account
acred fill github --only password --submit             # confirm the password
```

`account add` takes a host (`github.com`, `localhost:3000`), a page URL, or an origin as the site,
and prints the origin it saved. `account list` (`ls`) shows accounts without their secrets, and
`account rm` (`remove`) asks before deleting; scripts pass `--yes`.

A fill signs in: it fills the username, password, and code fields the page shows, and submits. With
`--only` it fills exactly those fields and does not submit unless told to. See
[field detection](docs/design.md#field-detection).

## Configuration

Preferences that should persist go in `~/.config/acred/config.yaml` (`$XDG_CONFIG_HOME`), or the file
named by `ACRED_CONFIG`. Today that is which browser to fill; flags and variables override it. The
first line gives editors completion and validation from the
[published schema](https://raw.githubusercontent.com/brettinternet/acred/main/schema/config.schema.json):

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/brettinternet/acred/main/schema/config.schema.json
browser:
    cdp-endpoint: http://127.0.0.1:9222 # or user-data-dir, not both
```

See [configuration](docs/design.md#configuration).

## MCP

`acred mcp [--user-data-dir <dir> | --cdp-endpoint <url>]` serves `list_accounts` and `fill` over stdio:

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
