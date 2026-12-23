#!/bin/sh
set -eu

cd "$(dirname "$0")"
version=$(cat VERSION)
rm -rf dist packages
mkdir -p packages/npm
sed "s/\"0\.0\.0\"/\"$version\"/" npm/package.json >packages/npm/package.json
cp npm/thegram.js npm/README.md ../LICENSE ../NOTICE packages/npm/
for target in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64 windows-arm64 windows-amd64; do
	name=thegram
	case $target in windows-*) name=thegram.exe ;; esac
	CGO_ENABLED=0 GOOS=${target%-*} GOARCH=${target#*-} go build -trimpath -buildvcs=false -ldflags "-s -w -X main.release=$version" -o "dist/$target/thegram" .
	mkdir "packages/npm/$target"
	cp "dist/$target/thegram" "packages/npm/$target/$name"
	cp ../LICENSE ../NOTICE "packages/npm/$target/"
	tar -czf "packages/thegram-$target.tar.gz" -C "packages/npm/$target" "$name" LICENSE NOTICE
	rm "packages/npm/$target/LICENSE" "packages/npm/$target/NOTICE"
done
cp install.sh install.ps1 dist/
(cd dist && shasum -a 256 install.sh install.ps1 ./*/thegram)
