#!/bin/sh
# Keep the suite selector callable independently of Make.
set -eu
exec go run scripts/test-packages.go "$@"
