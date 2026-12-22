#!/bin/sh
set -eu

cd "$(dirname "$0")"
for target in darwin linux; do
	GOOS=$target go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' .
done | sort -u | while read -r path version dir; do
	printf '%s %s\n\n' "$path" "$version"
	cat "$dir"/LICENSE*
	printf '\n----\n\n'
done >licenses.txt
