#!/bin/sh
# Prints passed=true when COMMIT has already passed the release gate, and
# passed=false otherwise:
#
#   scripts/gate-passed.sh "$(git rev-parse HEAD)"
#
# Only the latest gate started by hand for that exact commit counts. One that
# failed, was cancelled or is still running does not, and neither does a
# lookup that fails: the release then runs the gate itself.
set -eu

commit=${1:?usage: scripts/gate-passed.sh COMMIT}

latest=$(gh api --method GET 'repos/{owner}/{repo}/actions/workflows/release-gate.yml/runs' \
	-f head_sha="$commit" -f event=workflow_dispatch -f per_page=1 \
	--jq '.workflow_runs[0] | "\(.head_sha) \(.conclusion)"') || latest="lookup failed"

if [ "$latest" = "$commit success" ]; then
	echo "$commit already passed the release gate" >&2
	echo passed=true
else
	echo "$commit has not passed the release gate yet (latest: $latest)" >&2
	echo passed=false
fi
