#!/bin/sh
set -eu

version=$1
archives=$2
source=https://github.com/thegram-one/thegram-plugin-api/releases/download/cli-v$version

offer() {
	sum=$(shasum -a 256 "$archives/thegram-$2.tar.gz" | cut -d ' ' -f 1)
	printf '    on_%s do\n      url "%s/thegram-%s.tar.gz"\n      sha256 "%s"\n    end\n' "$1" "$source" "$2" "$sum"
}

cat <<EOF
class Thegram < Formula
  desc "Shared memory of decisions, rules and failures for coding agents"
  homepage "https://thegram.one"
  version "$version"
  license "Apache-2.0"

  on_macos do
$(offer arm darwin-arm64)
$(offer intel darwin-amd64)
  end

  on_linux do
$(offer arm linux-arm64)
$(offer intel linux-amd64)
  end

  def install
    bin.install "thegram"
  end

  def caveats
    <<~TEXT
      Connect your coding agents:
        thegram setup
      Before you uninstall, disconnect them:
        thegram uninstall
    TEXT
  end

  test do
    assert_equal version.to_s, shell_output("#{bin}/thegram version").strip
  end
end
EOF
