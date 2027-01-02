#!/bin/sh
# Writes the browser extension of the release $VERSION as the zip file $1, for the
# Chrome Web Store.
set -eu

fail() {
	printf 'extension:package: %s\n' "$*" >&2
	exit 1
}

# The store takes numbers alone, and each upload has to be newer than the last, so
# a prerelease would use up the version of its release.
version=${VERSION:-}
printf '%s\n' "$version" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$' ||
	fail "VERSION is required, as MAJOR.MINOR.PATCH: '$version'"

out=$1
cd "$(dirname "$0")/.."
mkdir -p "$(dirname "$out")"
out=$(cd "$(dirname "$out")" && pwd)/$(basename "$out")
stage=$(mktemp -d "${TMPDIR:-/tmp}/acred-extension.XXXXXX")
VERSION=$version sh scripts/build-extension.sh "$stage/files" >/dev/null

# The store refuses a manifest with a key, and gives the extension its ID itself.
sed '/^  "key": /d' "$stage/files/manifest.json" >"$stage/manifest.json"
mv "$stage/manifest.json" "$stage/files/manifest.json"
grep -q "^  \"version\": \"$version\",$" "$stage/files/manifest.json" || fail 'the manifest lacks the version'
! grep -q '"key"' "$stage/files/manifest.json" || fail 'the manifest has a key'

# Everything the manifest and the pages name, and no more.
expected='content.js
icon128.png
icon16.png
icon32.png
icon48.png
manifest.json
options.html
options.js
page.js
passkey.js
popup.html
popup.js
style.css
worker.js'
found=$(cd "$stage/files" && find . -type f | sed 's|^\./||' | LC_ALL=C sort)
[ "$found" = "$expected" ] || fail "the extension must have exactly:
$expected
found:
$found"

# zip adds to a file that exists, so it gets a new one; -m takes the sources away.
(cd "$stage/files" && printf '%s\n' "$expected" | zip -q -X -m "$stage/extension.zip" -@)
mv -f "$stage/extension.zip" "$out"
rmdir "$stage/files" "$stage"
printf 'Wrote %s\n' "$out"
