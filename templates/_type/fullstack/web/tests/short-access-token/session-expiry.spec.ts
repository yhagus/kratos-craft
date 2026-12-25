import { expect, test } from "@playwright/test";
import type { Page } from "@playwright/test";

import type { ApiClient } from "../../app/utils/api";
import { countSessions, createVerifiedAccount } from "../support/accounts";
import { expectDashboardOf, PROFILE_URL, REFRESH_URL } from "../support/session";
import { signIn } from "../support/signIn";

// These need an API with ACCESS_TOKEN_TTL=3s, so that access tokens really expire during a test.

declare global {
  interface Window {
    /** Nuxt puts this on the page. */
    useNuxtApp(): { $api: ApiClient };
  }
}

const EXPIRY_LIMIT_MS = 15_000;

/** Records the access token that the page used last. */
function watchAccessToken(page: Page): { hasExpired(): Promise<boolean> } {
  let authorization = "";
  page.on("request", (request) => {
    authorization = request.headers()["authorization"] ?? authorization;
  });
  return {
    async hasExpired() {
      const response = await page.request.get(PROFILE_URL, {
        headers: { Authorization: authorization },
      });
      return response.status() === 401;
    },
  };
}

test("refreshes once for all requests in flight and repeats them in full", async ({
  page,
  request,
}) => {
  const account = await createVerifiedAccount(request);
  const accessToken = watchAccessToken(page);
  await signIn(page, account);
  await expect.poll(accessToken.hasExpired, { timeout: EXPIRY_LIMIT_MS }).toBe(true);

  let refreshes = 0;
  page.on("request", (sent) => {
    if (sent.url() === REFRESH_URL && sent.method() === "POST") refreshes++;
  });
  // No page sends a body with an access token yet, so this uses the client that the pages use.
  const statuses = await page.evaluate(async () => {
    const { $api } = window.useNuxtApp();
    const results = await Promise.all([
      $api.PATCH("/api/v1/auth/me", { body: { name: "Countess Lovelace" } }),
      $api.GET("/api/v1/auth/me"),
      $api.GET("/api/v1/auth/sessions"),
    ]);
    return results.map(({ response }) => response.status);
  });

  expect(statuses).toEqual([200, 200, 200]);
  expect(refreshes).toBe(1);
  await page.reload();
  await expect(page.getByRole("region", { name: "Your profile" })).toContainText(
    "Countess Lovelace",
  );
});

test("keeps both tabs signed in when their access tokens expire together", async ({
  context,
  request,
}) => {
  const account = await createVerifiedAccount(request);
  const [first, second] = [await context.newPage(), await context.newPage()];
  const tokens = [watchAccessToken(first), watchAccessToken(second)];
  await signIn(first, account);
  await second.goto("/dashboard");

  for (let round = 0; round < 4; round++) {
    await Promise.all([expectDashboardOf(first, account), expectDashboardOf(second, account)]);
    for (const token of tokens) {
      await expect.poll(token.hasExpired, { timeout: EXPIRY_LIMIT_MS }).toBe(true);
    }
    await Promise.all([reopenDashboard(first), reopenDashboard(second)]);
  }
  await Promise.all([expectDashboardOf(first, account), expectDashboardOf(second, account)]);
});

test("closes the session on the API with an expired access token", async ({ page, request }) => {
  const account = await createVerifiedAccount(request);
  const accessToken = watchAccessToken(page);
  await signIn(page, account);
  expect(await countSessions(request, account)).toBe(1);
  await expect.poll(accessToken.hasExpired, { timeout: EXPIRY_LIMIT_MS }).toBe(true);

  await page.getByRole("button", { name: "Sign out" }).click();

  await expect(page.getByRole("main").getByRole("status")).toHaveText("You are signed out.");
  expect(await countSessions(request, account)).toBe(0);
});

/** Loads the profile again without loading the application again. */
async function reopenDashboard(page: Page): Promise<void> {
  await page.getByRole("link", { name: "Web application" }).click();
  await page.getByRole("link", { name: "Dashboard" }).click();
}
