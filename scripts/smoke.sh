#!/bin/sh
set -eu

acred_binary="$(pwd)/bin/acred"
smoke_dir="$(mktemp -d "${TMPDIR:-/tmp}/acred-smoke.XXXXXX")"
trap 'unlink "$smoke_dir/version.json" 2>/dev/null || :; unlink "$smoke_dir/usage.json" 2>/dev/null || :; unlink "$smoke_dir/help.txt" 2>/dev/null || :; rmdir "$smoke_dir" 2>/dev/null || :' EXIT

acred() {
  env -i PATH="$PATH" HOME="$smoke_dir" "$acred_binary" "$@"
}

acred --version
acred version
acred --json version > "$smoke_dir/version.json"
grep -q '"version":' "$smoke_dir/version.json"
acred --help > "$smoke_dir/help.txt"
acred account --help > "$smoke_dir/help.txt"
grep -q 'acred account' "$smoke_dir/help.txt"
acred fill --help > "$smoke_dir/help.txt"
grep -q 'acred fill' "$smoke_dir/help.txt"

if acred --json --bogus > "$smoke_dir/usage.json"; then
  printf '%s\n' 'unknown flag incorrectly succeeded' >&2
  exit 1
else
  test "$?" -eq 2
fi
grep -q '"code":"usage"' "$smoke_dir/usage.json"
