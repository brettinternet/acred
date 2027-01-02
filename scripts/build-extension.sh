#!/bin/sh
# Builds the browser extension into the directory $1, to load unpacked. The page
# and passkey scripts are copied, never built: a fill requires their exact bytes.
#
# The manifest names the release $VERSION, or what Git says of the checkout, such
# as 0.2.0-3-g1a2b3c4. A browser also wants a version of numbers alone, for which
# that of the source stands where the release has none.
set -eu
out=$1
cd "$(dirname "$0")/.."
release=${VERSION:-$(git describe --tags --match 'v*' --always --dirty 2>/dev/null || echo dev)}
release=${release#v}
version=$(printf '%s\n' "$release" | sed -nE 's/^([0-9]+\.[0-9]+\.[0-9]+)([-+].*)?$/\1/p')
mkdir -p "$out"
bun build extension/worker.ts extension/popup.ts extension/options.ts extension/content.ts \
	--target=browser --format=iife --outdir="$out"
cp extension/*.html extension/*.css extension/*.png internal/fill/page.js internal/fill/passkey.js "$out/"
sed -E -e "s/^(  \"version\": )\"([^\"]*)\"/\1\"${version:-\2}\"/" \
	-e "s/^(  \"version_name\": )\"[^\"]*\"/\1\"$release\"/" \
	extension/manifest.json >"$out/manifest.json"
