#!/bin/sh
# Lists the packages of one Go test suite, chosen by location: "feature" for
# those in tests/, "unit" for tests beside the code they exercise. Fails when
# the suite is empty, because go test would pass without testing anything.
set -eu
suite=$1
packages=$(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}} {{.Module.Path}}/tests{{end}}' ./...)
packages=$(printf '%s\n' "$packages" | awk -v suite="$suite" '
    NF == 2 && (index($1 "/", $2 "/") == 1) == (suite == "feature") { print $1 }')
if [ -z "$packages" ]; then
    echo "No $suite tests found" >&2
    exit 1
fi
printf '%s\n' "$packages"
