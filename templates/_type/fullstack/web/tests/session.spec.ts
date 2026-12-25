import { expect, test } from "@playwright/test";

import { administrator, apiUrl } from "./support/environment";
import { signIn, submitSignInForm } from "./support/signIn";

const AUTH_URL = `${apiUrl}/api/v1/auth`;

test("sends an anonymous visitor to sign in, then back to the requested page", async ({ page }) => {
  await page.goto("/dashboard?from=bookmark");

  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await expect(page.getByText(administrator.email)).toBeHidden();

  await submitSignInForm(page, administrator);

  await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
  await expect(page).toHaveURL("/dashboard?from=bookmark");
});

test("stays in the application when the link names another site", async ({ page }) => {
  await page.goto("/login?redirect=//example.com/dashboard");
  await submitSignInForm(page, administrator);

  await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
  await expect(page).toHaveURL("/dashboard");
});

test("shows the signed-in user's own profile", async ({ page }) => {
  await signIn(page, administrator);

  // The account that the seed creates.
  const profile = page.getByRole("region", { name: "Your profile" });
  await expect(profile.getByRole("definition")).toHaveText([
    "Administrator",
    administrator.email,
    "Yes",
    "admin",
    /\d{4}$/,
  ]);
});

test("refuses a wrong password without starting a session", async ({ page, context }) => {
  await page.goto("/login");
  await submitSignInForm(page, { email: administrator.email, password: "not-the-password" });

  await expect(page.getByRole("main").getByRole("alert")).toHaveText(
    "The email or password is incorrect.",
  );
  expect(await context.cookies()).toEqual([]);

  await page.goto("/dashboard");
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
});

test("names the fields to correct and moves to the first one", async ({ page }) => {
  await page.goto("/login");
  await submitSignInForm(page, { email: "not-an-email", password: "" });

  const email = page.getByLabel("Email");
  await expect(email).toHaveAccessibleDescription(/^Enter a valid email address/);
  await expect(page.getByLabel("Password")).toHaveAccessibleDescription(/^Enter your password/);
  await expect(email).toBeFocused();
});

test("explains that the API cannot be reached and lets the user try again", async ({ page }) => {
  await page.goto("/login");
  await page.route(`${AUTH_URL}/**`, (route) => route.abort());
  await submitSignInForm(page, administrator);
  await expect(page.getByRole("main").getByRole("alert")).toContainText("could not be reached");

  await page.unroute(`${AUTH_URL}/**`);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
});

test("keeps credentials out of storage and out of reach of scripts", async ({ page, context }) => {
  const { accessToken, refreshToken } = await signIn(page, administrator);

  const readable = await page.evaluate(() =>
    JSON.stringify([{ ...localStorage }, { ...sessionStorage }, document.cookie]),
  );
  expect(readable).not.toContain(accessToken);
  expect(readable).not.toContain(refreshToken);

  // The browser does hold the refresh cookie, so the check above had something to find.
  expect(await context.cookies(AUTH_URL)).toMatchObject([
    { name: "refresh_token", value: refreshToken, httpOnly: true, sameSite: "Strict" },
  ]);
});

test("ends access in the browser and on the API when signing out", async ({ page }) => {
  const { accessToken } = await signIn(page, administrator);
  const headers = { Authorization: `Bearer ${accessToken}` };
  expect((await page.request.get(`${AUTH_URL}/me`, { headers })).status()).toBe(200);

  // Leaves the dashboard in the browser's history, two steps before the sign-in page.
  await page.getByRole("link", { name: "Web application" }).click();
  await page.getByRole("link", { name: "Dashboard" }).click();
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByRole("main").getByRole("status")).toHaveText("You are signed out.");

  await page.goBack();
  await expect(page).toHaveURL("/");
  await page.goBack();
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await expect(page.getByText(administrator.email)).toBeHidden();

  expect((await page.request.get(`${AUTH_URL}/me`, { headers })).status()).toBe(401);
  expect((await page.request.post(`${AUTH_URL}/refresh`, { data: {} })).status()).toBe(401);
});

test("warns when the API did not confirm the sign-out", async ({ page }) => {
  await signIn(page, administrator);
  await page.route(`${AUTH_URL}/logout`, (route) => route.abort());
  await page.getByRole("button", { name: "Sign out" }).click();

  await expect(page.getByRole("main").getByRole("status")).toContainText(
    "your session may still be active",
  );
  await expect(page.getByRole("link", { name: "Dashboard" })).toBeHidden();
});

test("asks for a new sign-in when the session was revoked elsewhere", async ({ page }) => {
  const { accessToken } = await signIn(page, administrator);
  await page.getByRole("link", { name: "Web application" }).click();
  const headers = { Authorization: `Bearer ${accessToken}` };
  expect((await page.request.post(`${AUTH_URL}/logout`, { headers })).status()).toBe(204);

  await page.getByRole("link", { name: "Dashboard" }).click();

  await expect(page.getByRole("main").getByRole("status")).toContainText("session has ended");
  await submitSignInForm(page, administrator);
  await expect(page).toHaveURL("/dashboard");
});
