#!/bin/sh
# Fills the Go module and build caches with what the release gate compiles
# again and again: the dependencies of generated projects, and the generators
# and linters that they run. CI saves the result for the jobs of the gate.
# Run from the repository root. It tests nothing and needs no Docker.
set -eu

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off

go test -count=1 -run '^$' ./...
go build -o "$work/kratos-craft" ./cmd/kratos-craft

for pairing in postgres-gorm mysql-gorm postgres-sqlc mysql-sqlc mongodb-mongo-driver; do
	app="$work/$pairing"
	"$work/kratos-craft" "$app" --yes --no-git --no-install --unit-tests \
		--transport both --db "${pairing%%-*}" --orm "${pairing#*-}"
	(
		cd "$app"
		go build ./...
		go test -count=1 -run '^$' ./...
		make generate-check
	)
done

# make ci in the projects of TestOptionalProjects also lints, scans, tests
# with the race detector and builds with -trimpath.
for pairing in mysql-sqlc mongodb-mongo-driver; do
	(
		cd "$work/$pairing"
		go test -count=1 -race -covermode=atomic -coverpkg=./... -run '^$' ./...
		make build
		# Compiling the tools is enough. Whether their findings are acceptable
		# is for the gate to decide.
		make -k imports-check lint vuln || echo "warm-cache: ignored findings in $pairing" >&2
	)
done
