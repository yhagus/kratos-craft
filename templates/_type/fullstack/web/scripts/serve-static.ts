// Serves the static build the way a static host should: `pnpm serve:static [port]`.
import { existsSync } from "node:fs";
import { createServer } from "node:http";
import { fileURLToPath } from "node:url";

import sirv from "sirv";

const DEFAULT_PORT = "3000";

const directory = fileURLToPath(new URL("../.output/public", import.meta.url));
const port = Number(process.argv[2] ?? process.env.PORT ?? DEFAULT_PORT);
const host = process.env.HOST ?? "localhost";

if (!existsSync(`${directory}/200.html`)) {
  throw new Error("There is no build to serve. Run `pnpm build` first.");
}

// A path that is not a file gets 200.html with status 200 and no redirect. `dev` reads the files on
// every request, so a new build needs no restart.
const serveFile = sirv(directory, { single: "200.html", dev: true });

// Fails when the port is taken, so nobody tests another server by accident.
createServer((request, response) => serveFile(request, response)).listen(port, host, () => {
  console.log(`Serving ${directory} on http://${host}:${port}`);
});
