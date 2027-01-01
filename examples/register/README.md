# Register a test user

acred makes the password, fills the sign-up form, and signs in with it. Nobody sees it. See
[what you need](../README.md).

In this directory, point acred at this example's own store:

```sh
export ACRED_CONFIG="$PWD/acred.yaml" XDG_STATE_HOME="$PWD/.acred/state"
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

Back in the first, save an account for the new user. Type only the username:

```console
$ acred account add dev-user --site 'http://localhost:*' --generate-password
Username (empty to skip): dev@example.com
TOTP secret or otpauth URI (empty to skip):
Saved account "dev-user" for http://localhost:* with username, password
```

Start a browser with a profile here, on Linux (or with `chromium`):

```sh
google-chrome --user-data-dir="$PWD/.acred/profile" --remote-debugging-port=0 --no-first-run --no-default-browser-check http://localhost:8765/register &
```

or on macOS (or with `Chromium`):

```sh
open -na 'Google Chrome' --args --user-data-dir="$PWD/.acred/profile" --remote-debugging-port=0 --no-first-run --no-default-browser-check http://localhost:8765/register
```

Register:

```console
$ acred fill dev-user --only username,new-password --submit
Filled username, new-password of account "dev-user" on http://localhost:8765 (target 79EFFBAEE23E65CE3784E8EC37A63A2C), submitted
```

The page says "Account created". Now sign in as the new user.

Open <http://localhost:8765/login>

```console
$ acred fill dev-user
Filled username, password of account "dev-user" on http://localhost:8765 (target 79EFFBAEE23E65CE3784E8EC37A63A2C), submitted
```
