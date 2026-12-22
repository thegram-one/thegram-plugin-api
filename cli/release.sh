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
for target in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do
	tar -xzOf "$released/thegram-$target.tar.gz" thegram | cmp - "dist/$target/thegram"
done
thegram-ota publish-cli -token-file "$keys/admin-token" -key "$keys/cli-signing.ed25519" \
	-dir dist -version "$version" -git-sha "$(git rev-parse HEAD)" "$@"

./formula.sh "$version" "$released" >"$released/thegram.rb"
held=$(gh api "repos/$tap/contents/Formula/thegram.rb" --jq .sha 2>/dev/null || true)
gh api -X PUT "repos/$tap/contents/Formula/thegram.rb" --silent \
	-f message="thegram $version" -f content="$(base64 <"$released/thegram.rb" | tr -d '\n')" ${held:+-f sha="$held"}
echo "published thegram $version to ota.thegram.one and $tap"
