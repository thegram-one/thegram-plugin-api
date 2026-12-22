#!/bin/sh
set -eu

cd "$(dirname "$0")"
if [ -n "$(git status --porcelain -- .)" ]; then
	echo "commit the changes under cli/ first" >&2
	exit 1
fi
keys=${THEGRAM_RELEASE_KEYS:-$HOME/.config/thegram-ota}
./build.sh
thegram-ota publish-cli -token-file "$keys/admin-token" -key "$keys/cli-signing.ed25519" \
	-dir dist -version "$(cat VERSION)" -git-sha "$(git rev-parse HEAD)" "$@"
