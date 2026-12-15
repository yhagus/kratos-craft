#!/bin/sh
# Prints the release notes for one version, the body of its
# "## [VERSION]" section in CHANGELOG.md, without surrounding blank lines:
#
#   scripts/release-notes.sh 1.2.3 [CHANGELOG.md]
#
# Fails when the section is missing or empty, so a release cannot be
# published without notes.
set -eu

version=${1:?usage: scripts/release-notes.sh VERSION [CHANGELOG]}
changelog=${2:-CHANGELOG.md}

notes=$(awk -v heading="## [$version]" '
	index($0, "## [") == 1 { if (inside) exit; inside = index($0, heading) == 1; next }
	inside && /^\[[^]]+\]: / { exit }
	inside { print }
' "$changelog" | sed -e '/./,$!d')

if [ -z "$notes" ]; then
	echo "release-notes: $changelog has no notes for $version" >&2
	exit 1
fi
printf '%s\n' "$notes"
