# Sign in

acred fills a password and then a code, and refuses on a look-alike site. See
[what you need](../README.md).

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

Start a browser with a profile here, on Linux (or with `chromium`):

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

The page says "Welcome". Now go to the look-alike in the same tab.

Open <http://127.0.0.1:8766/login>

acred types nothing there, with or without a name:

```console
$ acred fill
acred: no saved account may be filled on the tab (no_matching_account)
  candidates:
    {"id":"79EFFBAEE23E65CE3784E8EC37A63A2C","url":"http://127.0.0.1:8766/login"}
$ acred fill example
acred: no tab is on a site of account "example" (no_matching_tab)
  candidates:
    {"id":"79EFFBAEE23E65CE3784E8EC37A63A2C","url":"http://127.0.0.1:8766/login"}
```
