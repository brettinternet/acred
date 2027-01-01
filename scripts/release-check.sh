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
mkdir -p "$output"

cleanup() {
  for root in "$stage/linux-x64" "$stage/linux-arm64" "$stage/macos-x64" "$stage/macos-arm64"; do
    for file in bin/acred acred.app/Contents/Info.plist acred.app/Contents/embedded.provisionprofile \
      acred.app/Contents/MacOS/acred acred.app/Contents/_CodeSignature/CodeResources \
      acred.app/Contents/CodeResources acred.app/Contents/Resources/AppIcon.icns \
      acred.app/Contents/Resources/NOTICE bin/NOTICE; do
      unlink "$root/$file" 2>/dev/null || :
    done
    for directory in bin acred.app/Contents/_CodeSignature acred.app/Contents/Resources \
      acred.app/Contents/MacOS acred.app/Contents acred.app; do
      rmdir "$root/$directory" 2>/dev/null || :
    done
    rmdir "$root" 2>/dev/null || :
  done
  unlink "$stage/built" 2>/dev/null || :
  rmdir "$stage" 2>/dev/null || :
}
trap cleanup EXIT

# Set by release-sign.sh. Without it the macOS bundles are unsigned, whatever
# identities the machine holds.
identity=${ACRED_RELEASE_IDENTITY:-}

# Archives without macOS metadata, which would add ._ members and extended
# attributes.
write_archive() {
  if tar --version | grep -q bsdtar; then
    COPYFILE_DISABLE=1 tar --no-mac-metadata --no-xattrs --no-acls --no-fflags "$@"
  else
    tar "$@"
  fi
}

# The members of a macOS archive, sorted as by the C locale. A notarized one has
# the stapled ticket (CodeResources), which an ad-hoc signature (-) cannot.
macos_members() {
  printf '%s\n' acred.app/ acred.app/Contents/
  if [ -n "$identity" ] && [ "$identity" != - ]; then
    printf '%s\n' acred.app/Contents/CodeResources
  fi
  printf '%s\n' acred.app/Contents/Info.plist acred.app/Contents/MacOS/ acred.app/Contents/MacOS/acred \
    acred.app/Contents/Resources/ acred.app/Contents/Resources/AppIcon.icns acred.app/Contents/Resources/NOTICE
  if [ -n "$identity" ]; then
    printf '%s\n' acred.app/Contents/_CodeSignature/ acred.app/Contents/_CodeSignature/CodeResources
  fi
  printf '%s\n' acred.app/Contents/embedded.provisionprofile bin/ bin/acred
}

build_archive() {
  goos=$1
  goarch=$2
  asset_os=$3
  asset_arch=$4
  native=$5
  archive="acred-v${version}-${asset_os}-${asset_arch}.tar.gz"

  root="$stage/${asset_os}-${asset_arch}"

  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" mise exec go -- go build \
    -trimpath \
    -ldflags "-s -w -X main.buildVersion=${version} -X main.buildCommit=${commit} -X main.buildTime=${build_time}" \
    -o "$stage/built" ./cmd/acred
  if [ "$native" = yes ]; then
    # Checked outside the bundle: macOS may refuse to launch an unsigned one.
    cp "$stage/built" "$output/native-acred"
  fi

  mkdir -p "$root/bin"
  if [ "$goos" = darwin ]; then
    VERSION=$version ACRED_CODESIGN_IDENTITY=${identity:-none} sh scripts/build-macos-bundle.sh "$stage/built" "$root"
    # An ad-hoc signature has nothing to notarize.
    if [ -n "$identity" ] && [ "$identity" != - ]; then
      sh scripts/notarize-macos-bundle.sh "$root/acred.app"
    fi
    write_archive -C "$root" -czf "$output/$archive" acred.app bin
    members=$(tar -tzf "$output/$archive" | LC_ALL=C sort)
    expected=$(macos_members)
    [ "$members" = "$expected" ] || fail "$archive must contain exactly:
$expected
found:
$members"
    tar -tvzf "$output/$archive" | grep -q ' bin/acred -> \.\./acred\.app/Contents/MacOS/acred$' ||
      fail "$archive: bin/acred must be a relative link to the bundle executable"
  else
    mv "$stage/built" "$root/bin/acred"
    # Beside the binary: the Homebrew formula takes bin for the archive's one directory.
    cp NOTICE "$root/bin/NOTICE"
    write_archive -C "$root" -czf "$output/$archive" bin/NOTICE bin/acred
    members=$(tar -tzf "$output/$archive" | LC_ALL=C sort)
    [ "$members" = "$(printf '%s\n' bin/NOTICE bin/acred)" ] ||
      fail "$archive must contain exactly bin/NOTICE and bin/acred; found: $members"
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
