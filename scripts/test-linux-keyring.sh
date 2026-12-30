#!/bin/sh
# Run the vault tests on Linux, including a live gnome-keyring with a throwaway
# keyring, in a disposable container. Needs Docker; never touches the host keyring.
set -eu

repo=$(cd "$(dirname "$0")/.." && pwd)

docker run --rm -v "$repo:/src:ro" -w /src -e GOFLAGS=-buildvcs=false golang:1.27 sh -euc '
	apt-get update -qq
	apt-get install -qq -y dbus gnome-keyring >/dev/null
	dbus-run-session -- sh -euc "
		printf throwaway | gnome-keyring-daemon --unlock --components=secrets >/dev/null
		ACRED_TEST_LIVE_KEYRING=1 go test -count=1 -v ./internal/vault
	"
'
