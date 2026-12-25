import { once } from "node:events";
import { createServer } from "node:http";

import { REFRESH_URL } from "./session";

const DELAY_MS = 500;

/**
 * Passes refresh requests on to the API and holds back its answers, as a slow network does. A route
 * handler cannot do this: its answers do not outlive the page.
 */
export async function startSlowApi() {
  const refreshed = Promise.withResolvers<void>();

  const server = createServer(async (request, response) => {
    const { cookie = "", origin = "" } = request.headers;
    const answer = await fetch(REFRESH_URL, {
      method: "POST",
      headers: { cookie, origin, "Content-Type": "application/json" },
      body: "{}",
    });
    const body = await answer.text();
    refreshed.resolve();
    setTimeout(
      () => response.writeHead(answer.status, [...answer.headers].flat()).end(body),
      DELAY_MS,
    );
  });
  // The browser sends the cookies of localhost to every port.
  server.listen(0, "localhost");
  await once(server, "listening");
  const address = server.address();
  if (typeof address !== "object" || !address) throw new Error("The slow API has no port.");

  return {
    refreshUrl: `http://localhost:${address.port}/api/v1/auth/refresh`,
    /** Resolves once the API has replaced the refresh cookie. The browser does not know yet. */
    refreshed: refreshed.promise,
    async [Symbol.asyncDispose]() {
      server.closeAllConnections();
      server.close();
    },
  };
}
