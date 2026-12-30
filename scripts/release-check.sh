#!/bin/sh
set -eu

fail() {
  printf 'release:check: %s\n' "$*" >&2
  exit 1
}

version=${VERSION:-}
commit=${COMMIT:-}
build_time=${BUILD_TIME:-}
[ -n "$version" ] || fail 'VERSION is required (for example, VERSION=0.1.0)'
[ -n "$commit" ] || fail 'COMMIT is required (the full release commit SHA)'
[ -n "$build_time" ] || fail 'BUILD_TIME is required (UTC RFC 3339, for example, 2026-12-30T12:00:00Z)'
printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.-]+)?$' || fail "invalid version: $version"
printf '%s\n' "$commit" | grep -Eq '^[0-9a-f]{40}$' || fail 'COMMIT must be a full lowercase 40-character Git SHA'
printf '%s\n' "$build_time" | grep -Eq '^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$' || fail 'BUILD_TIME must be UTC RFC 3339 with second precision'

host_goos=$(mise exec go -- go env GOOS)
host_goarch=$(mise exec go -- go env GOARCH)
case "$host_goos/$host_goarch" in
  linux/amd64) native_target='linux amd64 linux x64' ;;
  linux/arm64) native_target='linux arm64 linux arm64' ;;
  darwin/amd64) native_target='darwin amd64 macos x64' ;;
  darwin/arm64) native_target='darwin arm64 macos arm64' ;;
  *) fail "unsupported native host $host_goos/$host_goarch; use macOS or Linux amd64/arm64" ;;
esac

output="dist/release/v$version"
stage=$(mktemp -d "${TMPDIR:-/tmp}/acred-release-check.XXXXXX")
mkdir -p "$stage/bin" "$output"
trap 'unlink "$stage/bin/acred" 2>/dev/null || :; rmdir "$stage/bin" "$stage" 2>/dev/null || :' EXIT

build_archive() {
  goos=$1
  goarch=$2
  asset_os=$3
  asset_arch=$4
  native=$5
  archive="acred-v${version}-${asset_os}-${asset_arch}.tar.gz"

  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" mise exec go -- go build \
    -trimpath \
    -ldflags "-s -w -X main.buildVersion=${version} -X main.buildCommit=${commit} -X main.buildTime=${build_time}" \
    -o "$stage/bin/acred" ./cmd/acred
  tar -C "$stage" -czf "$output/$archive" bin/acred
  members=$(tar -tzf "$output/$archive")
  [ "$members" = 'bin/acred' ] || fail "$archive must contain exactly bin/acred; found: $members"

  if [ "$native" = yes ]; then
    mv -f "$stage/bin/acred" "$output/native-acred"
  fi
}

for target in \
  'linux amd64 linux x64' \
  'linux arm64 linux arm64' \
  'darwin amd64 macos x64' \
  'darwin arm64 macos arm64'
do
  # Build the host binary last so it can be retained and checked directly.
  # shellcheck disable=SC2086
  set -- $target
  if [ "$1/$2" = "$host_goos/$host_goarch" ]; then
    continue
  fi
  build_archive "$1" "$2" "$3" "$4" no
done

# shellcheck disable=SC2086
set -- $native_target
build_archive "$1" "$2" "$3" "$4" yes

[ -x "$output/native-acred" ] || fail 'native release binary was not built'
short_commit=$(printf '%.7s' "$commit")
expected="acred $version ($short_commit, built $build_time)"
actual=$("$output/native-acred" --version)
[ "$actual" = "$expected" ] || fail "native metadata mismatch: expected '$expected', got '$actual'"

actual=$("$output/native-acred" version)
[ "$actual" = "$expected" ] || fail "version subcommand mismatch: expected '$expected', got '$actual'"

json_actual=$("$output/native-acred" --json version)
printf '%s\n' "$json_actual" | grep -q "\"version\":\"$version\"" || fail "json version mismatch: $json_actual"

checksum_write() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$@"
  else
    shasum -a 256 "$@"
  fi
}

checksum_verify() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c "$1"
  else
    shasum -a 256 -c "$1"
  fi
}

(
  cd "$output"
  checksum_write \
    "acred-v${version}-linux-x64.tar.gz" \
    "acred-v${version}-linux-arm64.tar.gz" \
    "acred-v${version}-macos-x64.tar.gz" \
    "acred-v${version}-macos-arm64.tar.gz" > checksums.txt
  [ "$(wc -l < checksums.txt | tr -d ' ')" = 4 ] || exit 1
  checksum_verify checksums.txt
)

printf 'Validated release assets in %s\n' "$output"
printf 'Native metadata: %s\n' "$actual"
printf 'Archives: acred-v%s-{linux-x64,linux-arm64,macos-x64,macos-arm64}.tar.gz\n' "$version"
printf 'Checksums: %s/checksums.txt\n' "$output"
