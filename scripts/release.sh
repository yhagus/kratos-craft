#!/bin/sh
# Builds the release artifacts for one version into a directory:
#
#   scripts/release.sh 1.2.3 dist
#
# For each supported platform it cross-compiles a static kratos-craft with
# the version stamped in, and packs it with LICENSE, NOTICE and
# THIRD_PARTY_NOTICES as kratos-craft_<os>_<arch>.tar.gz (.zip on Windows).
# checksums.txt lists the SHA-256 of every archive; install.sh verifies a
# download against it. Asset names carry no version, so
# releases/latest/download/<asset> always resolves. Templates are embedded
# in the binary, so they share its version. Run from the repository root.
set -eu

version=${1:?usage: scripts/release.sh VERSION DIST}
dist=${2:?usage: scripts/release.sh VERSION DIST}
targets=${TARGETS:-"darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64"}
pkg=github.com/yhagus/kratos-craft/cmd/kratos-craft

# One semantic version names the CLI and its templates: MAJOR.MINOR.PATCH
# with an optional pre-release, without a leading v.
if ! printf '%s\n' "$version" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$'; then
	echo "release: $version is not a semantic version such as 1.2.3" >&2
	exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
	sha256() { sha256sum "$@"; }
else
	sha256() { shasum -a 256 "$@"; }
fi

mkdir -p "$dist"
dist=$(cd "$dist" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# THIRD_PARTY_NOTICES reproduces the license and notice files of the Go
# toolchain and of every module linked into any of the binaries.
for target in $targets; do
	GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go list -deps \
		-f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' "$pkg"
done | sort -u >"$work/modules"
{
	echo "kratos-craft $version includes the following third-party software."
	echo
	echo "================================================================"
	echo "Go standard library and runtime ($(go env GOVERSION))"
	echo "================================================================"
	# Some packaged toolchains omit the file; the license is BSD-3-Clause.
	cat "$(go env GOROOT)/LICENSE" 2>/dev/null || echo "BSD-3-Clause, see https://go.dev/LICENSE"
	while read -r path modversion dir; do
		echo
		echo "================================================================"
		echo "$path $modversion"
		echo "================================================================"
		found=
		for file in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* "$dir"/NOTICE*; do
			[ -f "$file" ] || continue
			found=1
			cat "$file"
			echo
		done
		if [ -z "$found" ]; then
			echo "release: no license file in $path $modversion" >&2
			exit 1
		fi
	done <"$work/modules"
} >"$dist/THIRD_PARTY_NOTICES"

for target in $targets; do
	goos=${target%/*}
	goarch=${target#*/}
	binary=kratos-craft
	[ "$goos" = windows ] && binary=kratos-craft.exe
	stage="$work/${goos}_$goarch"
	mkdir -p "$stage"
	GOOS=$goos GOARCH=$goarch CGO_ENABLED=0 go build -trimpath \
		-ldflags "-s -w -X github.com/yhagus/kratos-craft/internal/cli.Version=$version" \
		-o "$stage/$binary" "$pkg"
	cp LICENSE NOTICE "$dist/THIRD_PARTY_NOTICES" "$stage/"
	archive="kratos-craft_${goos}_$goarch"
	if [ "$goos" = windows ]; then
		rm -f "$dist/$archive.zip"
		(cd "$stage" && zip -q -X "$dist/$archive.zip" "$binary" LICENSE NOTICE THIRD_PARTY_NOTICES)
	else
		COPYFILE_DISABLE=1 tar -C "$stage" -czf "$dist/$archive.tar.gz" "$binary" LICENSE NOTICE THIRD_PARTY_NOTICES
	fi
done

(cd "$dist" && sha256 kratos-craft_*.tar.gz kratos-craft_*.zip) | sort -k 2 >"$dist/checksums.txt.tmp"
mv "$dist/checksums.txt.tmp" "$dist/checksums.txt"
