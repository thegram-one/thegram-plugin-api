#!/bin/sh
set -eu

main() {
	origin=${THEGRAM_UPDATES:-https://ota.thegram.one}
	case $(uname -s) in
	Darwin) os=darwin ;;
	Linux) os=linux ;;
	*) echo "thegram: macOS and Linux only for now (this is $(uname -s))" >&2; exit 1 ;;
	esac
	case $(uname -m) in
	arm64 | aarch64) arch=arm64 ;;
	x86_64 | amd64) arch=amd64 ;;
	*) echo "thegram: no program for $(uname -m)" >&2; exit 1 ;;
	esac
	dir=${THEGRAM_HOME:-$HOME/.thegram}/bin
	mkdir -p "$dir"
	chmod 700 "${dir%/bin}"
	temp=$(mktemp "$dir/.install-XXXXXX")
	trap 'rm -f "$temp"' EXIT
	curl -fsSL "$origin/cli/$os-$arch/thegram" -o "$temp"
	chmod 755 "$temp"
	mv -f "$temp" "$dir/thegram"
	trap - EXIT
	if [ $# -eq 0 ] && (: </dev/tty) 2>/dev/null; then
		exec "$dir/thegram" setup </dev/tty
	fi
	exec "$dir/thegram" setup "$@"
}

main "$@"
