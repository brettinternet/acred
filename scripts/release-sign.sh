#!/bin/sh
# Runs release-check.sh with the Developer ID identity, so the macOS bundles are
# signed, notarized, and stapled. For the release workflow only: it adds a
# temporary keychain to the user's search list and deletes it on exit.
#
# Besides release-check.sh's VERSION, COMMIT, and BUILD_TIME, it reads the
# release secrets DEVELOPER_ID_P12_BASE64, DEVELOPER_ID_P12_PASSWORD,
# NOTARY_KEY_P8_BASE64, NOTARY_KEY_ID, and NOTARY_ISSUER_ID.
set -eu

fail() {
  printf 'release-sign: %s\n' "$*" >&2
  exit 1
}

[ "${GITHUB_ACTIONS:-}" = true ] || fail 'runs only in GitHub Actions'
for name in DEVELOPER_ID_P12_BASE64 DEVELOPER_ID_P12_PASSWORD NOTARY_KEY_P8_BASE64 NOTARY_KEY_ID NOTARY_ISSUER_ID; do
  eval "[ -n \"\${$name:-}\" ]" || fail "$name is empty"
done

umask 077
work=$(mktemp -d "${TMPDIR:-/tmp}/acred-sign.XXXXXX")
keychain=$work/signing.keychain-db

cleanup() {
  security delete-keychain "$keychain" >/dev/null 2>&1 || :
  unlink "$work/certificate.p12" 2>/dev/null || :
  unlink "$work/notary.p8" 2>/dev/null || :
  rmdir "$work" 2>/dev/null || :
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

printf '%s' "$DEVELOPER_ID_P12_BASE64" | base64 -d >"$work/certificate.p12" || fail 'DEVELOPER_ID_P12_BASE64 is not base64'
printf '%s' "$NOTARY_KEY_P8_BASE64" | base64 -d >"$work/notary.p8" || fail 'NOTARY_KEY_P8_BASE64 is not base64'

password=$(openssl rand -hex 24)
security create-keychain -p "$password" "$keychain"
security set-keychain-settings -lut 21600 "$keychain"
security unlock-keychain -p "$password" "$keychain"
# Apple's intermediate, which a runner may lack and the .p12 may not carry. It
# goes first: importing it after a .p12 that does carry it fails.
security import packaging/macos/DeveloperIDCA.cer -k "$keychain"
security import "$work/certificate.p12" -k "$keychain" -f pkcs12 -P "$DEVELOPER_ID_P12_PASSWORD" -T /usr/bin/codesign ||
  fail 'cannot import DEVELOPER_ID_P12_BASE64 with DEVELOPER_ID_P12_PASSWORD'
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$password" "$keychain" >/dev/null

# codesign finds identities only in keychains on the search list.
existing=$(security list-keychains -d user | sed 's/^[[:space:]]*"//; s/"$//')
(
  IFS='
'
  # shellcheck disable=SC2086
  security list-keychains -d user -s "$keychain" $existing
)

identity=$(sh scripts/build-macos-bundle.sh --identity "$keychain")
if [ -z "$identity" ]; then
  security find-identity -p codesigning "$keychain" >&2
  fail 'DEVELOPER_ID_P12_BASE64 holds no valid Developer ID Application identity listed in packaging/macos/embedded.provisionprofile'
fi

# The archives keep the modes of the files built from here on.
umask 022
unset DEVELOPER_ID_P12_BASE64 DEVELOPER_ID_P12_PASSWORD NOTARY_KEY_P8_BASE64
export NOTARY_KEY="$work/notary.p8" NOTARY_KEY_ID NOTARY_ISSUER_ID
ACRED_RELEASE_IDENTITY=$identity sh scripts/release-check.sh
