import { expect, test } from "@playwright/test";
import type { BrowserContext, Page } from "@playwright/test";

import { createVerifiedAccount, revokeSessions } from "./support/accounts";
import type { Account } from "./support/accounts";
import { apiUrl } from "./support/environment";
import {
  expectDashboardOf,
  expectSignedOut,
  expectSignedOutForGood,
  PROFILE_URL,
  REFRESH_URL,
} from "./support/session";
import { signIn, submitSignInForm } from "./support/signIn";
import { startSlowApi } from "./support/slowApi";

const LOGIN_URL = `${apiUrl}/api/v1/auth/login`;
const LOGOUT_URL = `${apiUrl}/api/v1/auth/logout`;

/** Signs in and opens the dashboard in two tabs that share the session. */
async function openTwoTabs(context: BrowserContext, account: Account): Promise<[Page, Page]> {
  const first = await context.newPage();
  await signIn(first, account);
  const second = await context.newPage();
  await second.goto("/dashboard");
  await expectDashboardOf(second, account);
  return [first, second];
}

/** Lets the API handle the request but keeps its answer from the page until `release` is called. */
async function holdAnswer(page: Page, url: string) {
  const answered = Promise.withResolvers<void>();
  const released = Promise.withResolvers<void>();
  await page.route(url, async (route) => {
    const response = await route.fetch();
    answered.resolve();
    await released.promise;
    await route.fulfill({ response });
  });
  return { answered: answered.promise, release: released.resolve };
}

test("restores the session after a reload and in a new tab", async ({ page, context, request }) => {
  const account = await createVerifiedAccount(request);
  await signIn(page, account);

  const visited: string[] = [];
  page.on("framenavigated", (frame) => visited.push(new URL(frame.url()).pathname));
  await page.reload();
  await expectDashboardOf(page, account);
  expect(visited).not.toContain("/login");

  const newTab = await context.newPage();
  await newTab.goto("/dashboard");
  await expectDashboardOf(newTab, account);
  await expectDashboardOf(page, account);
});

test("keeps both tabs signed in when they refresh at the same time", async ({
  context,
  request,
}) => {
  const account = await createVerifiedAccount(request);
  const [first, second] = await openTwoTabs(context, account);

  for (let round = 0; round < 20; round++) {
    await Promise.all([first.reload(), second.reload()]);
    await Promise.all([expectDashboardOf(first, account), expectDashboardOf(second, account)]);
  }
});

test("survives a reload that interrupts a refresh", async ({ page, request }) => {
  const account = await createVerifiedAccount(request);
  await signIn(page, account);
  await using slowApi = await startSlowApi();
  await page.route(REFRESH_URL, (route) => route.continue({ url: slowApi.refreshUrl }));

  await page.reload();
  await slowApi.refreshed;
  await page.reload();

  await expectDashboardOf(page, account);
});

test("signs out every tab", async ({ context, request }) => {
  const [first, second] = await openTwoTabs(context, await createVerifiedAccount(request));

  await first.getByRole("button", { name: "Sign out" }).click();

  await expect(first.getByRole("main").getByRole("status")).toHaveText("You are signed out.");
  await expect(second.getByRole("main").getByRole("status")).toHaveText("You are signed out.");
  await expectSignedOutForGood(first);
  await expectSignedOutForGood(second);
});

test("ends access in every tab once the session is revoked elsewhere", async ({
  context,
  request,
}) => {
  const account = await createVerifiedAccount(request);
  const [first, second] = await openTwoTabs(context, account);
  await revokeSessions(request, account);

  await first.getByRole("link", { name: "Web application" }).click();
  await first.getByRole("link", { name: "Dashboard" }).click();

  await expect(first.getByRole("main").getByRole("status")).toContainText("session has ended");
  await expect(second.getByRole("main").getByRole("status")).toContainText("session has ended");
  await expectSignedOutForGood(first);
  await expectSignedOutForGood(second);
});

test("ignores a refresh that answers after the sign-out", async ({ context, request }) => {
  // Without locks, the sign-out does not wait for the refresh and really finishes first.
  await context.addInitScript(() => Reflect.deleteProperty(Navigator.prototype, "locks"));
  const [first, second] = await openTwoTabs(context, await createVerifiedAccount(request));
  const refresh = await holdAnswer(second, REFRESH_URL);
  await second.reload();
  await refresh.answered;

  await first.getByRole("button", { name: "Sign out" }).click();
  await expect(first.getByRole("main").getByRole("status")).toHaveText("You are signed out.");
  refresh.release();

  await expect(second.getByRole("main").getByRole("status")).toHaveText("You are signed out.");
  await expectSignedOutForGood(second);
  await expectSignedOut(first);
});

test("ignores a late refresh even if the API kept the session open", async ({
  context,
  request,
}) => {
  const [first, second] = await openTwoTabs(context, await createVerifiedAccount(request));
  const refresh = await holdAnswer(second, REFRESH_URL);
  await second.reload();
  await refresh.answered;

  await first.route(LOGOUT_URL, (route) => route.abort());
  await first.getByRole("button", { name: "Sign out" }).click();
  await expect(first.getByRole("button", { name: "Signing out" })).toBeVisible();
  const profileRequests: string[] = [];
  second.on("request", (sent) => {
    if (sent.url() === PROFILE_URL) profileRequests.push(sent.method());
  });
  refresh.release();

  await expectSignedOut(second);
  // The dashboard did not open for a moment either.
  expect(profileRequests).toEqual([]);
  await expectSignedOutForGood(second);
  await expectSignedOut(first);
});

test("stays signed out when the API did not confirm it, until the next sign-in", async ({
  page,
  request,
}) => {
  const account = await createVerifiedAccount(request);
  await signIn(page, account);
  await page.route(LOGOUT_URL, (route) => route.abort());
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByRole("main").getByRole("status")).toContainText("may still be active");

  await expectSignedOutForGood(page);

  await submitSignInForm(page, account);
  await expectDashboardOf(page, account);
  await page.reload();
  await expectDashboardOf(page, account);
});

test("shows the new user after another tab signed in as someone else", async ({
  context,
  request,
}) => {
  const [firstUser, secondUser] = await Promise.all([
    createVerifiedAccount(request),
    createVerifiedAccount(request),
  ]);
  const second = await context.newPage();
  await second.goto("/login");
  const first = await context.newPage();
  await signIn(first, firstUser);
  await expectDashboardOf(first, firstUser);

  await submitSignInForm(second, secondUser);

  await expectDashboardOf(second, secondUser);
  await expectDashboardOf(first, secondUser);
  await expect(first.getByText(firstUser.email)).toBeHidden();
});

test("keeps a new sign-in that finishes after another tab signed out", async ({
  context,
  request,
}) => {
  const [firstUser, secondUser] = await Promise.all([
    createVerifiedAccount(request),
    createVerifiedAccount(request),
  ]);
  const second = await context.newPage();
  await second.goto("/login");
  const first = await context.newPage();
  await signIn(first, firstUser);
  const login = await holdAnswer(second, LOGIN_URL);
  await submitSignInForm(second, secondUser);
  await login.answered;

  await first.getByRole("button", { name: "Sign out" }).click();
  await expect(first.getByRole("button", { name: "Signing out" })).toBeVisible();
  login.release();

  await expectDashboardOf(second, secondUser);
  await expectDashboardOf(first, secondUser);
  await Promise.all([first.reload(), second.reload()]);
  await expectDashboardOf(second, secondUser);
  await expectDashboardOf(first, secondUser);
});

test("keeps the session when the API cannot be reached", async ({ page, request }) => {
  const account = await createVerifiedAccount(request);
  await signIn(page, account);
  await page.route(REFRESH_URL, (route) => route.abort());
  await page.reload();
  await expect(page.getByRole("main").getByRole("alert")).toContainText("could not be reached");

  await page.unroute(REFRESH_URL);
  await page.getByRole("button", { name: "Try again" }).click();
  await expectDashboardOf(page, account);
});

for (const { status, errorCode, explanation } of [
  { status: 503, errorCode: "SERVICE_UNAVAILABLE", explanation: "went wrong on the server" },
  { status: 429, errorCode: "RATE_LIMITED", explanation: "Too many attempts" },
]) {
  test(`keeps the session when the API answers ${status}`, async ({ page, request }) => {
    const account = await createVerifiedAccount(request);
    await signIn(page, account);
    await page.route(REFRESH_URL, (route) =>
      route.fulfill({ status, json: { statusCode: status, errorCode, message: "Not now" } }),
    );
    await page.reload();
    await expect(page.getByRole("main").getByRole("alert")).toContainText(explanation);

    await page.unroute(REFRESH_URL);
    await page.getByRole("button", { name: "Try again" }).click();
    await expectDashboardOf(page, account);
  });
}

test("sends a refused request only once more", async ({ page, request }) => {
  await signIn(page, await createVerifiedAccount(request));
  await page.getByRole("link", { name: "Web application" }).click();
  const requests: string[] = [];
  page.on("request", (sent) => requests.push(`${sent.method()} ${sent.url()}`));
  const refusal = { statusCode: 401, errorCode: "AUTH_UNAUTHENTICATED", message: "Not signed in" };
  await page.route(PROFILE_URL, (route) => route.fulfill({ status: 401, json: refusal }));

  await page.getByRole("link", { name: "Dashboard" }).click();

  await expect(page.getByRole("main").getByRole("alert")).toBeVisible();
  expect(requests).toEqual([`GET ${PROFILE_URL}`, `POST ${REFRESH_URL}`, `GET ${PROFILE_URL}`]);
});
