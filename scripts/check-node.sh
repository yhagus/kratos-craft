#!/bin/sh
# Checks that the web application pins the latest Node.js LTS patch, before a
# release:
#
#   scripts/check-node.sh [WEB_DIR]
#
# Reads the release index from nodejs.org (or NODE_INDEX) and takes the
# highest version of the newest LTS line. Neither generation nor make check
# runs it, so both work offline.
set -eu

web=${1:-templates/_type/fullstack/web}
index=${NODE_INDEX:-https://nodejs.org/dist/index.tab}

pinned=$(cat "$web/.nvmrc")
if ! grep -Fq "\"node\": \"$pinned\"" "$web/package.json"; then
	echo "check-node: engines.node in $web/package.json differs from .nvmrc ($pinned)" >&2
	exit 1
fi

# Column 1 is the version and column 10 the LTS name, "-" outside LTS.
latest=$(curl -fsSL "$index" | awk -F '\t' '$1 ~ /^v[0-9]/ && $10 != "" && $10 != "-" { print substr($1, 2) }' |
	sort -t . -k 1,1n -k 2,2n -k 3,3n | tail -n 1)
if [ -z "$latest" ]; then
	echo "check-node: no LTS version found in $index" >&2
	exit 1
fi

if [ "$pinned" != "$latest" ]; then
	echo "check-node: $web pins Node.js $pinned, the latest LTS patch is $latest" >&2
	echo "Update .nvmrc and engines.node, then check the web package with that version." >&2
	exit 1
fi
echo "Node.js $pinned is the latest LTS patch."
