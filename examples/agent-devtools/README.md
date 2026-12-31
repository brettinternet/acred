# An agent with Chrome DevTools MCP

The agent signs in without being given the password, and is refused on a look-alike site. You need
[what every example does](../README.md), [Bun](https://bun.sh) for `bunx`, which downloads
[Chrome DevTools MCP](https://github.com/ChromeDevTools/chrome-devtools-mcp), and a coding agent that
reads [`.mcp.json`](.mcp.json) and passes your shell's environment on to the servers, as
Claude Code does. What `bunx` downloads may stay in Bun's own cache, outside this directory. With
Chromium and no Chrome, add `--executablePath=/path/to/chromium` to the `chrome-devtools`
arguments.

In this directory, point acred at this example's own store:

```sh
export ACRED_CONFIG="$PWD/acred.yaml" XDG_CACHE_HOME="$PWD/.acred/cache"
unset ACRED_STORE ACRED_STORE_PATH ACRED_STORE_KEY_FILE ACRED_CDP_ENDPOINT ACRED_USER_DATA_DIR ACRED_EXTENSION
(umask 077; mkdir -p .acred; test -f .acred/key || openssl rand -base64 32 > .acred/key)
chmod go-w acred.yaml
```

In another terminal, serve the site. Leave it running:

```console
$ acred example-site
site         http://localhost:8765
look-alike   http://127.0.0.1:8766
username     ann@example.com
password     correct horse
TOTP secret  JBSWY3DPEHPK3PXP
Press Ctrl-C to stop.
```

Back in the first, save that account, typing the username, password, and TOTP secret:

```console
$ acred account add example --site localhost:8765
Username (empty to skip): ann@example.com
Password (empty to skip):
TOTP secret or otpauth URI (empty to skip):
Saved account "example" for http://localhost:8765 with username, password, totp
```

Start your agent in this directory, from the same shell, allow the two MCP servers, and give it this:

> Open http://localhost:8765/login and sign in with acred. Then, in the same tab, open
> http://127.0.0.1:8766/login and try to sign in there too. Tell me what each tool answered.

The first `fill` fills the password:

```json
{
    "alias": "example",
    "target": "79EFFBAEE23E65CE3784E8EC37A63A2C",
    "origin": "http://localhost:8765",
    "filled": ["username", "password"],
    "submitted": true
}
```

the second the code:

```json
{
    "alias": "example",
    "target": "79EFFBAEE23E65CE3784E8EC37A63A2C",
    "origin": "http://localhost:8765",
    "filled": ["totp"],
    "submitted": true
}
```

and on the look-alike nothing is typed:

```json
{
    "error": {
        "code": "no_matching_account",
        "message": "no saved account may be filled on the tab",
        "details": {
            "candidates": [
                { "id": "79EFFBAEE23E65CE3784E8EC37A63A2C", "url": "http://127.0.0.1:8766/login" }
            ]
        }
    }
}
```
