#!/bin/sh
set -eu

acred_binary="$(pwd)/bin/acred"
smoke_dir="$(mktemp -d "${TMPDIR:-/tmp}/acred-smoke.XXXXXX")"
trap 'unlink "$smoke_dir/version.json" 2>/dev/null || :; unlink "$smoke_dir/usage.json" 2>/dev/null || :; unlink "$smoke_dir/help.txt" 2>/dev/null || :; unlink "$smoke_dir/mcp.json" 2>/dev/null || :; unlink "$smoke_dir/.acred/.gitignore" 2>/dev/null || :; rmdir "$smoke_dir/.acred" 2>/dev/null || :; rmdir "$smoke_dir" 2>/dev/null || :' EXIT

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

# Over stdio, mcp writes nothing but protocol messages to stdout, with no browser.
# No tool is called, so the store is never opened. The sleep lets the replies
# leave before EOF.
(
  cd "$smoke_dir"
  {
    printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"1"}}}'
    printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/initialized"}'
    printf '%s\n' '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
    sleep 1
  } | acred mcp > mcp.json
)
test -f "$smoke_dir/.acred/.gitignore"
test "$(wc -l < "$smoke_dir/mcp.json")" -eq 2
test "$(grep -c '^{"jsonrpc":"2.0",' "$smoke_dir/mcp.json")" -eq 2
grep -q '"name":"fill"' "$smoke_dir/mcp.json"
if grep -q '"save_account"' "$smoke_dir/mcp.json"; then
  printf '%s\n' 'save_account is offered without --allow-save' >&2
  exit 1
fi

if acred --json mcp --bogus > "$smoke_dir/mcp.json" 2>/dev/null; then
  printf '%s\n' 'unknown mcp flag incorrectly succeeded' >&2
  exit 1
else
  test "$?" -eq 2
fi
test ! -s "$smoke_dir/mcp.json"

if acred --json --bogus > "$smoke_dir/usage.json"; then
  printf '%s\n' 'unknown flag incorrectly succeeded' >&2
  exit 1
else
  test "$?" -eq 2
fi
grep -q '"code":"usage"' "$smoke_dir/usage.json"
