#!/bin/sh
# Runs a command in web/ inside the development container. Without one, it
# installs the dependencies from the lockfile and starts the application.
# Example: docker compose exec web sh /app/scripts/web-container.sh pnpm check
set -eu
cd /app/web

wanted="Node.js $(cat .nvmrc) and pnpm $(node -p 'require("./package.json").engines.pnpm')"
found="Node.js $(node -p process.versions.node) and pnpm $(cd / && pnpm --version)"
if [ "$found" != "$wanted" ]; then
    echo "This container has $found, but web/ requires $wanted." >&2
    echo "Set the Node.js version in Dockerfile.web.dev, then run: docker compose up -d --build web" >&2
    exit 1
fi

# Everything written to the checkout belongs to its owner, not to root.
# Docker creates the volume, and the directory it covers in the checkout,
# as root: give both to that owner, who may install on the host later.
owner=$(stat -c %u:%g .)
for dir in node_modules /mnt/web/node_modules "$HOME"; do
    [ "$(stat -c %u:%g "$dir")" = "$owner" ] || chown "$owner" "$dir"
done

if [ $# -eq 0 ]; then
    set -- sh -c 'pnpm install --frozen-lockfile && exec pnpm dev'
fi
exec setpriv --reuid "${owner%:*}" --regid "${owner#*:}" --clear-groups "$@"
