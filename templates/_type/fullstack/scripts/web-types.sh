#!/bin/sh
# Writes the web client's TypeScript types from the OpenAPI document, or
# reports every changed, missing or additional file in web/app/generated
# without touching it. Neither installs anything.
# Usage: web-types.sh generate|check
set -eu
mode=$1
out=web/app/generated
install='cd web && pnpm install --frozen-lockfile'

# Stops with what is missing and the command that provides it.
need() {
    echo "The web client's types need $1. Run: $2" >&2
    exit 1
}

node_pin=$(cat web/.nvmrc)
node=$(node --version 2>/dev/null) || node=none
case $node in
    "v${node_pin%%.*}".*) ;;
    *) need "Node.js $node_pin (found: $node)" "nvm install $node_pin" ;;
esac
# Any other pnpm release would download the pinned one when it runs in web/.
pnpm_pin=$(sed -n 's/.*"packageManager": "pnpm@\([^"+]*\).*/\1/p' web/package.json)
pnpm=$(pnpm --version 2>/dev/null) || pnpm=none
[ "$pnpm" = "$pnpm_pin" ] || need "pnpm $pnpm_pin (found: $pnpm)" "npm install --global pnpm@$pnpm_pin"
[ -d web/node_modules ] || need "the dependencies of web/" "$install"

# Writes the types into directory $1, relative to web/. By default pnpm
# installs outdated dependencies before it runs a script; this makes it fail.
generate() {
    OUT=$1 pnpm_config_verify_deps_before_run=error pnpm --dir web run generate:api && return
    echo "Could not generate the web client's types. If the dependencies of web/ are out of date, run: $install" >&2
    exit 1
}

if [ "$mode" = generate ]; then
    generate app/generated
    exit
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
generate "$tmp"
{
    if [ -d "$out" ]; then (cd "$out" && find . -type f); fi
    (cd "$tmp" && find . -type f)
} | sed 's|^\./||' | sort -u | (
    failed=0
    while IFS= read -r file; do
        if [ ! -e "$tmp/$file" ]; then
            echo "Out of sync: $out/$file (no longer generated, run: rm $out/$file)"
            failed=1
        elif ! cmp -s "$out/$file" "$tmp/$file"; then
            echo "Out of sync: $out/$file (run: make generate)"
            failed=1
        fi
    done
    exit "$failed"
)
