# Use a password manager

The account holds commands, and each value is read from the manager as it is filled. [`op`](op) stands
in for 1Password's, with the example site's fake account; with the real one, use its
[references](../../README.md#use-your-password-manager). See [what you need](../README.md).

In this directory, point acred at this example's own store:

```sh
export ACRED_CONFIG="$PWD/acred.yaml" XDG_STATE_HOME="$PWD/.acred/state"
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

Back in the first, save the commands. There is nothing to type, but saving a command takes your
approval: the system's dialog on macOS, and elsewhere a `y` at the terminal.

```console
$ acred account add example --site localhost:8765 --username-command './op read op://dev/example/username' --password-command './op read op://dev/example/password' --totp-command './op read "op://dev/example/one-time password?attribute=otp"'
Saved account "example" for http://localhost:8765 with username, password, totp
```

The commands run from the directory acred runs in, so stay here. Start a browser with a profile here,
on Linux (or with `chromium`):

```sh
google-chrome --user-data-dir="$PWD/.acred/profile" --remote-debugging-port=0 --no-first-run --no-default-browser-check http://localhost:8765/login &
```

or on macOS (or with `Chromium`):

```sh
open -na 'Google Chrome' --args --user-data-dir="$PWD/.acred/profile" --remote-debugging-port=0 --no-first-run --no-default-browser-check http://localhost:8765/login
```

Fill the password, then the code:

```console
$ acred fill
Filled username, password of account "example" on http://localhost:8765 (target 79EFFBAEE23E65CE3784E8EC37A63A2C), submitted
$ acred fill
Filled totp of account "example" on http://localhost:8765 (target 79EFFBAEE23E65CE3784E8EC37A63A2C), submitted
```
