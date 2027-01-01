#!/bin/sh
# Installs a built binary as <root>/bin/acred. On macOS, with a provisioning
# profile and a signing identity, the binary goes into a signed <root>/acred.app
# and bin/acred links to it. Otherwise bin/acred is the plain binary.
#
# usage: build-macos-bundle.sh <binary> [<root>]
#        build-macos-bundle.sh --identity <keychain>
#
# --identity prints the signing identity in <keychain> that the profile lists,
# or nothing.
#
# ACRED_CODESIGN_IDENTITY  signs with this identity instead of discovering one;
#                          "none" assembles an unsigned bundle on any system
# ACRED_TEAM_ID            replaces the profile's Team ID
# VERSION                  becomes the bundle version
set -eu

usage='usage: build-macos-bundle.sh <binary> [<root>] | --identity <keychain>'
binary=${1:?$usage}
root=${2:-.}
profile=packaging/macos/embedded.provisionprofile
contents=$root/acred.app/Contents

fail() {
  printf 'build-macos-bundle: %s\n' "$*" >&2
  exit 1
}

# Removes only what this script and codesign write, so anything else stops the build.
remove_previous() {
  for file in "$root/bin/acred" "$contents/Info.plist" "$contents/embedded.provisionprofile" \
    "$contents/MacOS/acred" "$contents/MacOS/acred.cstemp" "$contents/_CodeSignature/CodeResources" \
    "$contents/Resources/AppIcon.icns" "$contents/Resources/NOTICE"; do
    if [ -e "$file" ] || [ -L "$file" ]; then
      unlink "$file"
    fi
  done
  for directory in "$contents/_CodeSignature" "$contents/Resources" "$contents/MacOS" "$contents" "$root/acred.app"; do
    if [ -d "$directory" ]; then
      rmdir "$directory"
    fi
  done
}

decode_profile() {
  work=$(mktemp -d "${TMPDIR:-/tmp}/acred-bundle.XXXXXX")
  trap 'unlink "$work/profile.plist" 2>/dev/null || :; unlink "$work/entitlements.plist" 2>/dev/null || :; rmdir "$work" 2>/dev/null || :' EXIT
  security cms -D -i "$profile" -o "$work/profile.plist" || fail "cannot decode $profile"
}

# Prints the hash of a Developer ID Application identity whose certificate the
# profile lists. Signing with any other certificate yields a bundle macOS kills.
# Searches the given keychain, or else the user's keychains.
find_identity() {
  available=$(security find-identity -v -p codesigning "$@" |
    awk '/"Developer ID Application: / { print $2 }')
  index=0
  while certificate=$(plutil -extract "DeveloperCertificates.$index" raw -o - "$work/profile.plist" 2>/dev/null); do
    hash=$(printf '%s' "$certificate" | base64 -d | shasum -a 1 | cut -c 1-40 | tr a-f A-F)
    if printf '%s\n' "$available" | grep -qx "$hash"; then
      printf '%s\n' "$hash"
      return
    fi
    index=$((index + 1))
  done
}

if [ "$binary" = --identity ]; then
  decode_profile
  find_identity "${2:?$usage}"
  exit 0
fi

remove_previous
mkdir -p "$root/bin"

identity=${ACRED_CODESIGN_IDENTITY:-}
if [ "$identity" != none ]; then
  if [ "$(uname -s)" = Darwin ] && [ -f "$profile" ]; then
    decode_profile
    identity=${identity:-$(find_identity)}
    if [ -z "$identity" ]; then
      printf 'build-macos-bundle: no Developer ID Application identity matches %s; bin/acred is unsigned\n' "$profile" >&2
    fi
  else
    identity=
  fi
  if [ -z "$identity" ]; then
    mv "$binary" "$root/bin/acred"
    exit 0
  fi
fi

mkdir -p "$contents/MacOS" "$contents/Resources"
mv "$binary" "$contents/MacOS/acred"
cp packaging/macos/Info.plist "$contents/Info.plist"
cp "$profile" "$contents/embedded.provisionprofile"
cp packaging/macos/AppIcon.icns "$contents/Resources/AppIcon.icns"
cp NOTICE "$contents/Resources/NOTICE"

# Bundle versions are numbers only, so a prerelease or build suffix is dropped.
version=${VERSION:-}
version=${version%%[-+]*}
if printf '%s\n' "$version" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+'; then
  # Both version keys hold the only 0.0.0 strings in the file.
  sed "s|<string>0\.0\.0</string>|<string>$version</string>|" packaging/macos/Info.plist >"$contents/Info.plist"
fi

if [ "$identity" != none ]; then
  team=${ACRED_TEAM_ID:-$(plutil -extract TeamIdentifier.0 raw -o - "$work/profile.plist")}
  printf '%s\n' "$team" | grep -Eqx '[A-Z0-9]{10}' || fail "invalid Team ID: $team"
  sed "s/@TEAM_ID@/$team/g" packaging/macos/entitlements.plist.tmpl >"$work/entitlements.plist"
  codesign --force --options runtime --timestamp \
    --entitlements "$work/entitlements.plist" --sign "$identity" "$root/acred.app"
  codesign --verify --strict "$root/acred.app"
fi
ln -s ../acred.app/Contents/MacOS/acred "$root/bin/acred"
