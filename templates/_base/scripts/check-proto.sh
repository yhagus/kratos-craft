#!/bin/sh
set -eu
generated=$1
{
    find api internal -type f \( -name '*.pb.go' -o -name '*.swagger.json' \)
    (cd "$generated" && find . -type f | sed 's|^\./||')
} | sort -u | (
    failed=0
    while IFS= read -r file; do
        if ! cmp -s "$file" "$generated/$file"; then
            echo "Out of sync: $file"
            failed=1
        fi
    done
    exit "$failed"
)
