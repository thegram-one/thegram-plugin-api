#!/bin/sh
set -eu

cd "$(dirname "$0")"
version=$(cat VERSION)
rm -rf dist
for target in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do
	CGO_ENABLED=0 GOOS=${target%-*} GOARCH=${target#*-} go build -trimpath -buildvcs=false -ldflags "-s -w -X main.release=$version" -o "dist/$target/thegram" .
done
cp install.sh dist/install.sh
(cd dist && shasum -a 256 install.sh ./*/thegram)
