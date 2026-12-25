#!/bin/sh
# Writes the web client's TypeScript types from the OpenAPI document, or
# reports every changed, missing or additional file in web/app/generated
# without touching it. Neither installs anything.
# Usage: web-types.sh generate|check
set -eu
mode=$1
out=web/app/generated
install='cd web && pnpm install --frozen-lockfile'

sh scripts/web-tools.sh "The web client's types"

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
