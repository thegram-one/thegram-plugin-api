#!/bin/sh
set -eu

cd "$(dirname "$0")"
version=$(cat VERSION)
rm -rf dist packages
mkdir -p packages/npm
sed "s/\"0\.0\.0\"/\"$version\"/" npm/package.json >packages/npm/package.json
cp npm/thegram.js npm/README.md ../LICENSE ../NOTICE packages/npm/
for target in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do
	CGO_ENABLED=0 GOOS=${target%-*} GOARCH=${target#*-} go build -trimpath -buildvcs=false -ldflags "-s -w -X main.release=$version" -o "dist/$target/thegram" .
	mkdir "packages/npm/$target"
	cp "dist/$target/thegram" "packages/npm/$target/"
	cp ../LICENSE ../NOTICE "dist/$target/"
	tar -czf "packages/thegram-$target.tar.gz" -C "dist/$target" thegram LICENSE NOTICE
	rm "dist/$target/LICENSE" "dist/$target/NOTICE"
done
cp install.sh dist/install.sh
(cd dist && shasum -a 256 install.sh ./*/thegram)
