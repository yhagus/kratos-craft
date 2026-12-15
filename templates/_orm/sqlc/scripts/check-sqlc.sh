#!/bin/sh
# Regenerates the sqlc bindings from a scratch copy of sqlc.yaml, the
# migrations and the queries, then reports every changed, missing or
# additional file in internal/data/sqlcdb. Usage: check-sqlc.sh 'sqlc command'
set -eu
sqlc=$1
out=internal/data/sqlcdb
queries=internal/data/queries
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/$(dirname "$queries")"
cp sqlc.yaml "$tmp/"
cp -R migrations "$tmp/migrations"
cp -R "$queries" "$tmp/$queries"
# The command is deliberately split into words, e.g. "go run module@version".
$sqlc -f "$tmp/sqlc.yaml" generate
{
    if [ -d "$out" ]; then (cd "$out" && find . -type f); fi
    (cd "$tmp/$out" && find . -type f)
} | sed 's|^\./||' | sort -u | (
    failed=0
    while IFS= read -r file; do
        if ! cmp -s "$out/$file" "$tmp/$out/$file"; then
            echo "Out of sync: $out/$file"
            failed=1
        fi
    done
    exit "$failed"
)
