#!/bin/sh
# Installs kratos-craft on macOS or Linux and starts its wizard:
#
#   curl -fsSL https://raw.githubusercontent.com/yhagus/kratos-craft/main/install.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/yhagus/kratos-craft/main/install.sh | sh -s -- billing-api
#
# It downloads the release archive for this platform and checksums.txt,
# and refuses to unpack, install or run a binary whose SHA-256 does not
# match. Arguments after `sh -s --` go to kratos-craft; its wizard reads
# from the terminal even though the script itself arrives on stdin.
# Without arguments and without a terminal (CI, containers) it only installs.
#
# Environment:
#   KRATOS_CRAFT_VERSION       release to install, such as 1.2.3 (default: latest)
#   KRATOS_CRAFT_INSTALL_DIR   directory for the binary (default: $HOME/.local/bin)
#   KRATOS_CRAFT_DOWNLOAD_URL  directory holding the release assets
#                              (default: the GitHub release of that version)
#   KRATOS_CRAFT_NO_WIZARD     set to 1 to only install when given no arguments
set -eu

repo=https://github.com/yhagus/kratos-craft
version=${KRATOS_CRAFT_VERSION:-latest}
install_dir=${KRATOS_CRAFT_INSTALL_DIR:-${HOME:?set HOME or KRATOS_CRAFT_INSTALL_DIR}/.local/bin}

fail() {
	echo "kratos-craft install: $*" >&2
	exit 1
}

if [ -n "${KRATOS_CRAFT_DOWNLOAD_URL:-}" ]; then
	base=${KRATOS_CRAFT_DOWNLOAD_URL%/}
elif [ "$version" = latest ]; then
	base=$repo/releases/latest/download
else
	base=$repo/releases/download/v${version#v}
fi

case $(uname -s) in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) fail "unsupported system $(uname -s); on Windows download the zip from $repo/releases or run go install github.com/yhagus/kratos-craft/cmd/kratos-craft@latest" ;;
esac
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) fail "unsupported architecture $(uname -m)" ;;
esac
archive=kratos-craft_${os}_$arch.tar.gz

download() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$1"
	else
		fail "curl or wget is required"
	fi
}

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	else
		openssl dgst -sha256 -r "$1" | cut -d ' ' -f 1
	fi
}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

download "$base/checksums.txt" "$work/checksums.txt" || fail "cannot download $base/checksums.txt"
download "$base/$archive" "$work/$archive" || fail "cannot download $base/$archive"
want=$(awk -v name="$archive" '$2 == name { print $1 }' "$work/checksums.txt")
[ -n "$want" ] || fail "checksums.txt lists no $archive"
got=$(sha256 "$work/$archive")
[ "$got" = "$want" ] || fail "checksum mismatch for $archive: got $got, want $want; nothing was installed"

tar -xzf "$work/$archive" -C "$work" kratos-craft
mkdir -p "$install_dir"
mv "$work/kratos-craft" "$install_dir/kratos-craft"
chmod 0755 "$install_dir/kratos-craft"
echo "Installed $("$install_dir/kratos-craft" --version) to $install_dir/kratos-craft" >&2
case :$PATH: in
*:"$install_dir":*) ;;
*) echo "Add $install_dir to PATH to run kratos-craft by name." >&2 ;;
esac

if [ $# -eq 0 ]; then
	# A bare run starts the wizard only where someone can answer it:
	# opening /dev/tty fails without a controlling terminal.
	[ "${KRATOS_CRAFT_NO_WIZARD:-}" != 1 ] || exit 0
	[ -t 1 ] && (: </dev/tty) 2>/dev/null || exit 0
	echo >&2
fi
# Piped into sh, stdin still holds the script; kratos-craft then prompts
# on the controlling terminal, or runs unattended without one.
exec "$install_dir/kratos-craft" "$@"
