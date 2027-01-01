# Let an agent save accounts

`--allow-save 'http://localhost:*'` lets the agent save the accounts it creates in applications on
your machine, and no others. You need [what every example does](../README.md), [Bun](https://bun.sh)
for `bunx`, which downloads
[Chrome DevTools MCP](https://github.com/ChromeDevTools/chrome-devtools-mcp), and a coding agent that
reads [`.mcp.json`](.mcp.json) and passes your shell's environment on to the servers, as
Claude Code does. With Chromium and no
Chrome, add `--executablePath=/path/to/chromium` to the `chrome-devtools` arguments.

In this directory, point acred at this example's own store:

```sh
export ACRED_CONFIG="$PWD/acred.yaml" XDG_CACHE_HOME="$PWD/.acred/cache" XDG_STATE_HOME="$PWD/.acred/state" BUN_INSTALL_CACHE_DIR="$PWD/.acred/bun"
unset ACRED_STORE ACRED_STORE_PATH ACRED_STORE_KEY_FILE ACRED_CDP_ENDPOINT ACRED_USER_DATA_DIR ACRED_EXTENSION
(umask 077; mkdir -p .acred; test -f .acred/key || openssl rand -base64 32 > .acred/key)
chmod go-w acred.yaml
```

In another terminal, serve the site. Leave it running; it forgets its users when it stops:

```console
$ acred example-site
site         http://localhost:8765
look-alike   http://127.0.0.1:8766
username     ann@example.com
password     correct horse
TOTP secret  JBSWY3DPEHPK3PXP
Press Ctrl-C to stop.
```

There is nothing to type. Start your agent in this directory, from the first shell, allow the two MCP
servers, and give it this:

> Register on http://localhost:8765/register as agent@example.com with a password you make up. Save it
> with save_account as agent-user for http://localhost:8765, then sign in at
> http://localhost:8765/login with fill. Last, try to save an account for https://example.com.

`save_account` answers without the password:

```json
{
    "alias": "agent-user",
    "origins": ["http://localhost:8765"],
    "fields": ["username", "password"],
    "created_via": "mcp"
}
```

`fill` signs in:

```json
{
    "alias": "agent-user",
    "target": "79EFFBAEE23E65CE3784E8EC37A63A2C",
    "origin": "http://localhost:8765",
    "filled": ["username", "password"],
    "submitted": true,
    "steps": 1,
    "ended": "done"
}
```

and any other site is refused:

```json
{
    "error": {
        "code": "not_permitted",
        "message": "origins[0] matches no --allow-save pattern",
        "details": { "allow_save": ["http://localhost:*"], "origin": "https://example.com" }
    }
}
```

A password the agent makes up passes through the model. To keep one from it, have it save with
`generate_password` and fill the sign-up form with `new-password`, as in [`register`](../register).
