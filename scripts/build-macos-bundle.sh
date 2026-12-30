#!/bin/sh
# Installs a built binary as bin/acred. On macOS, with a provisioning profile and
# a signing identity, the binary goes into a signed acred.app and bin/acred links
# to it. Otherwise bin/acred is the plain binary.
#
# usage: build-macos-bundle.sh <binary>
#
# ACRED_CODESIGN_IDENTITY  signs with this identity instead of discovering one
# ACRED_TEAM_ID            replaces the profile's Team ID
# VERSION                  becomes the bundle version
set -eu

binary=${1:?usage: build-macos-bundle.sh <binary>}
profile=packaging/macos/embedded.provisionprofile
contents=acred.app/Contents

fail() {
  printf 'build-macos-bundle: %s\n' "$*" >&2
  exit 1
}

# Removes only what this script and codesign write, so anything else stops the build.
remove_previous() {
  for file in bin/acred "$contents/Info.plist" "$contents/embedded.provisionprofile" \
    "$contents/MacOS/acred" "$contents/MacOS/acred.cstemp" "$contents/_CodeSignature/CodeResources"; do
    if [ -e "$file" ] || [ -L "$file" ]; then
      unlink "$file"
    fi
  done
  for directory in "$contents/_CodeSignature" "$contents/MacOS" "$contents" acred.app; do
    if [ -d "$directory" ]; then
      rmdir "$directory"
    fi
  done
}

# Prints the hash of a Developer ID Application identity whose certificate the
# profile lists. Signing with any other certificate yields a bundle macOS kills.
find_identity() {
  available=$(security find-identity -v -p codesigning |
    awk '/"Developer ID Application: / { print $2 }')
  index=0
  while certificate=$(plutil -extract "DeveloperCertificates.$index" raw -o - "$1" 2>/dev/null); do
    hash=$(printf '%s' "$certificate" | base64 -d | shasum -a 1 | cut -c 1-40 | tr a-f A-F)
    if printf '%s\n' "$available" | grep -qx "$hash"; then
      printf '%s\n' "$hash"
      return
    fi
    index=$((index + 1))
  done
}

remove_previous

identity=
if [ "$(uname -s)" = Darwin ] && [ -f "$profile" ]; then
  work=$(mktemp -d "${TMPDIR:-/tmp}/acred-bundle.XXXXXX")
  trap 'unlink "$work/profile.plist" 2>/dev/null || :; unlink "$work/entitlements.plist" 2>/dev/null || :; rmdir "$work" 2>/dev/null || :' EXIT
  security cms -D -i "$profile" -o "$work/profile.plist" || fail "cannot decode $profile"

  identity=${ACRED_CODESIGN_IDENTITY:-$(find_identity "$work/profile.plist")}
  if [ -z "$identity" ]; then
    printf 'build-macos-bundle: no Developer ID Application identity matches %s; bin/acred is unsigned\n' "$profile" >&2
  fi
fi

if [ -z "$identity" ]; then
  mv "$binary" bin/acred
  exit 0
fi

team=${ACRED_TEAM_ID:-$(plutil -extract TeamIdentifier.0 raw -o - "$work/profile.plist")}
printf '%s\n' "$team" | grep -Eqx '[A-Z0-9]{10}' || fail "invalid Team ID: $team"
sed "s/@TEAM_ID@/$team/g" packaging/macos/entitlements.plist.tmpl >"$work/entitlements.plist"

mkdir -p "$contents/MacOS"
mv "$binary" "$contents/MacOS/acred"
cp packaging/macos/Info.plist "$contents/Info.plist"
cp "$profile" "$contents/embedded.provisionprofile"

# Bundle versions are numbers only, so a prerelease or build suffix is dropped.
version=${VERSION:-}
version=${version%%[-+]*}
if printf '%s\n' "$version" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+'; then
  plutil -replace CFBundleShortVersionString -string "$version" "$contents/Info.plist"
  plutil -replace CFBundleVersion -string "$version" "$contents/Info.plist"
fi

codesign --force --options runtime --timestamp \
  --entitlements "$work/entitlements.plist" --sign "$identity" acred.app
codesign --verify --strict acred.app
ln -s ../acred.app/Contents/MacOS/acred bin/acred
