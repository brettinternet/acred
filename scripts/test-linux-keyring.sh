#!/bin/sh
# Run a test that needs a Linux keyring in a disposable container: the vault
# tests (default), or `compiled`, which is task test:compiled. Needs Docker;
# never touches the host keyring.
set -eu

repo=$(cd "$(dirname "$0")/.." && pwd)

case ${1:-vault} in
vault)
	docker run --rm -v "$repo:/src:ro" -w /src -e GOFLAGS=-buildvcs=false golang:1.27 sh -euc '
		apt-get update -qq
		apt-get install -qq -y dbus gnome-keyring >/dev/null
		dbus-run-session -- sh -euc "
			printf throwaway | gnome-keyring-daemon --unlock --components=secrets >/dev/null
			ACRED_TEST_LIVE_KEYRING=1 go test -count=1 -v ./internal/vault
		"
	'
	;;
compiled)
	# The tools come from mise.toml, as in CI. The source is copied, since the
	# build and Bun write into it. Chrome needs more than Docker's 64 MB of /dev/shm.
	docker run --rm --init --shm-size=1g -v "$repo:/src:ro" \
		-e DEBIAN_FRONTEND=noninteractive -e MISE_TRUSTED_CONFIG_PATHS=/work -e MISE_EXEC_AUTO_INSTALL=false -e GOFLAGS=-buildvcs=false \
		debian:trixie-slim sh -euc '
		apt-get update -qq
		apt-get install -qq -y --no-install-recommends ca-certificates chromium curl dbus gnome-keyring procps >/dev/null
		case $(dpkg --print-architecture) in
		amd64) arch=x64 ;;
		*) arch=arm64 ;;
		esac
		curl -fsSL -o /usr/local/bin/mise "https://github.com/jdx/mise/releases/download/v2026.12.22/mise-v2026.12.22-linux-$arch"
		chmod +x /usr/local/bin/mise
		mkdir /work
		tar -C /src --exclude=./.git --exclude=./.worktrees --exclude=./.acred --exclude=./bin --exclude=./dist \
			--exclude=node_modules -cf - . | tar -C /work -xf -
		cd /work
		mise install --quiet bun go task
		mise exec task -- task test:compiled
	'
	;;
*)
	echo "usage: $0 [vault|compiled]" >&2
	exit 2
	;;
esac
