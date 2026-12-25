#!/bin/sh
# Checks that the tools of web/ are installed, in the versions it pins.
# Otherwise it fails and prints the command that provides the missing one. It
# installs nothing itself.
# Usage: web-tools.sh <what needs them, in the plural> [chromium]
set -eu
user=$1
browser=${2-}

need() {
    echo "$user need $1. Run: $2" >&2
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
install='cd web && pnpm install --frozen-lockfile'
[ -d web/node_modules ] || need "the dependencies of web/" "$install"
[ "$browser" = chromium ] || exit 0

# Playwright names the directories of the builds it pins without downloading
# them, and marks a finished download with a file. By default pnpm installs
# outdated dependencies before it runs a command; this makes it fail.
builds=$(pnpm_config_verify_deps_before_run=error \
    pnpm --dir web exec playwright install --dry-run --only-shell chromium) ||
    need "up-to-date dependencies in web/" "$install"
printf '%s\n' "$builds" | sed -n 's/^ *Install location: *//p' | (
    found=0
    while IFS= read -r build; do
        [ -f "$build/INSTALLATION_COMPLETE" ] || exit 1
        found=1
    done
    [ "$found" = 1 ]
) || need "the Chromium build that Playwright pins" "cd web && pnpm exec playwright install --only-shell chromium"
