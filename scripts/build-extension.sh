#!/bin/sh
# Builds the browser extension into the directory $1, to load unpacked. The page
# script is copied, never built: a fill requires its exact bytes.
set -eu
out=$1
cd "$(dirname "$0")/.."
mkdir -p "$out"
bun build extension/worker.ts extension/popup.ts extension/options.ts extension/content.ts \
	--target=browser --format=iife --outdir="$out"
cp extension/manifest.json extension/*.html extension/*.css extension/*.png internal/fill/page.js "$out/"
