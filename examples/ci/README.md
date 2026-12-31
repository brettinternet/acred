# Sign in from CI

A CI runner has no keyring and nobody to type, so make the account on your machine in the
[file store](../../docs/design.md#file-store), commit the sealed files, and give the key to CI as a
secret. [`sign-in.yaml`](sign-in.yaml) is a GitHub Actions workflow that signs in with them. See
[what you need](../README.md).

In this directory, point acred at this example's own store:

```sh
export ACRED_CONFIG="$PWD/acred.yaml" XDG_CACHE_HOME="$PWD/.acred/cache"
unset ACRED_STORE ACRED_STORE_PATH ACRED_STORE_KEY_FILE ACRED_CDP_ENDPOINT ACRED_USER_DATA_DIR ACRED_EXTENSION
(umask 077; mkdir -p .acred; test -f .acred/key || openssl rand -base64 32 > .acred/key)
chmod go-w acred.yaml
```

Save the fake account of `acred example-site`: `ann@example.com`, `correct horse`, and the TOTP
secret `JBSWY3DPEHPK3PXP`.

```console
$ acred account add example --site localhost:8765
Username (empty to skip): ann@example.com
Password (empty to skip):
TOTP secret or otpauth URI (empty to skip):
Saved account "example" for http://localhost:8765 with username, password, totp
```

Then, in a repository of your own:

1. Copy `acred.yaml` and `accounts/` to its root, and `sign-in.yaml` to `.github/workflows/`. The
   files in `accounts/` are sealed with the key, but their names and sites can be read.
2. Give it the key: `gh secret set ACRED_KEY < .acred/key`, run here with `--repo`.
3. Run the workflow: `gh workflow run sign-in.yaml`.

Its "Sign in" step shows:

```text
Filled username, password of account "example" on http://localhost:8765 (target 79EFFBAEE23E65CE3784E8EC37A63A2C), submitted
Filled totp of account "example" on http://localhost:8765 (target 79EFFBAEE23E65CE3784E8EC37A63A2C), submitted
```

To sign in to your own application, save its account instead and start it where the workflow starts
the example site.
