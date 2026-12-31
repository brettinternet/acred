#!/bin/sh
# Notarizes a signed app bundle and staples the ticket to it. Exits nonzero
# unless the bundle ends up stapled.
#
# usage: notarize-macos-bundle.sh <app>
#
# NOTARY_KEY        path of the App Store Connect API key
# NOTARY_KEY_ID     its key ID
# NOTARY_ISSUER_ID  its issuer ID
set -eu

app=${1:?usage: notarize-macos-bundle.sh <app>}
: "${NOTARY_KEY:?}" "${NOTARY_KEY_ID:?}" "${NOTARY_ISSUER_ID:?}"

fail() {
  printf 'notarize-macos-bundle: %s\n' "$*" >&2
  exit 1
}

work=$(mktemp -d "${TMPDIR:-/tmp}/acred-notarize.XXXXXX")
trap 'unlink "$work/acred.zip" 2>/dev/null || :; unlink "$work/result.json" 2>/dev/null || :; rmdir "$work" 2>/dev/null || :' EXIT

notarytool() {
  xcrun notarytool "$@" --key "$NOTARY_KEY" --key-id "$NOTARY_KEY_ID" --issuer "$NOTARY_ISSUER_ID"
}

field() {
  plutil -extract "$1" raw -o - "$work/result.json" 2>/dev/null || :
}

ditto -c -k --keepParent "$app" "$work/acred.zip"

# A submission that reaches no verdict (network failure or timeout) is sent once
# more. notarytool can exit 0 for an Invalid one, so only the status counts.
attempt=1
while :; do
  notarytool submit "$work/acred.zip" --wait --timeout 30m --output-format json >"$work/result.json" || :
  cat "$work/result.json"
  printf '\n'
  status=$(field status)
  id=$(field id)
  case "$status" in
    Accepted) break ;;
    Invalid | Rejected) attempt=2 ;;
  esac
  if [ "$attempt" -ge 2 ]; then
    if [ -n "$id" ]; then
      notarytool log "$id" || :
    fi
    fail "$app was not notarized (status: ${status:-none})"
  fi
  attempt=$((attempt + 1))
  sleep 30
done

# The ticket can take a moment to become available after acceptance.
attempt=1
until xcrun stapler staple "$app"; do
  [ "$attempt" -lt 5 ] || fail "cannot staple $app"
  attempt=$((attempt + 1))
  sleep 30
done
xcrun stapler validate "$app"
codesign --verify --deep --strict "$app"
