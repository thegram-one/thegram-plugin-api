#!/bin/sh
set -eu

cd "$(dirname "$0")"
if [ -n "$(git status --porcelain -- .)" ]; then
	echo "commit the changes under cli/ first" >&2
	exit 1
fi
keys=${THEGRAM_RELEASE_KEYS:-$HOME/.config/thegram-ota}
repo=thegram-one/thegram-plugin-api
tap=thegram-one/homebrew-tap
version=$(cat VERSION)
released=$(mktemp -d)
trap 'rm -rf "$released"' EXIT

./build.sh
gh release download "cli-v$version" -R "$repo" -D "$released" -p '*.tar.gz'
for target in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64 windows-arm64 windows-amd64; do
	name=thegram
	case $target in windows-*) name=thegram.exe ;; esac
	tar -xzOf "$released/thegram-$target.tar.gz" "$name" | cmp - "dist/$target/thegram"
done
thegram-ota publish-cli -token-file "$keys/admin-token" -key "$keys/cli-signing.ed25519" \
	-dir dist -version "$version" -git-sha "$(git rev-parse HEAD)" "$@"

gh repo clone "$tap" "$released/tap" -- -q
mkdir -p "$released/tap/Formula"
./formula.sh "$version" "$released" >"$released/tap/Formula/thegram.rb"
git -C "$released/tap" add Formula/thegram.rb
if ! git -C "$released/tap" diff --cached --quiet; then
	git -C "$released/tap" commit -q -m "thegram $version"
	git -C "$released/tap" push -q
fi
echo "published thegram $version to ota.thegram.one and $tap"
