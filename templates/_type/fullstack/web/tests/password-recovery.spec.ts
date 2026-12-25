import { expect, test } from "@playwright/test";
import type { Page, Request } from "@playwright/test";

import { createVerifiedAccount, uniqueEmail } from "./support/accounts";
import { apiUrl } from "./support/environment";
import { readMailTo, waitForMailedLink } from "./support/mail";
import { signIn, submitSignInForm } from "./support/signIn";

const RESET_URL = `${apiUrl}/api/v1/auth/password/reset`;

/** Asks for a link on the forgotten-password page, which must be open, and returns the answer. */
async function requestLink(page: Page, email: string): Promise<string> {
  await expect(page.getByRole("heading", { name: "Forgot your password?" })).toBeVisible();
  await page.getByLabel("Email").fill(email);
  await page.getByRole("button", { name: "Send reset link" }).click();
  await expect(page.getByRole("heading", { name: "Check your email" })).toBeFocused();

  return page.getByRole("main").innerText();
}

async function saveNewPassword(page: Page, password: string): Promise<void> {
  await page.getByLabel("New password").fill(password);
  await page.getByRole("button", { name: "Save new password" }).click();
}

test("replaces a forgotten password through the emailed link", async ({ page, request }) => {
  const account = await createVerifiedAccount(request);

  await page.goto("/login");
  await page.getByRole("link", { name: "Forgot your password?" }).click();
  await requestLink(page, account.email);

  await page.goto(await waitForMailedLink(request, account.email, "/reset-password"));
  await saveNewPassword(page, "second-password");

  await expect(page).toHaveURL("/login");
  await expect(page.getByRole("main").getByRole("status")).toHaveText(
    "Your password is changed. Sign in with the new one.",
  );

  await submitSignInForm(page, account);
  await expect(page.getByRole("main").getByRole("alert")).toHaveText(
    "The email or password is incorrect.",
  );

  await submitSignInForm(page, { email: account.email, password: "second-password" });
  await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Your profile" })).toContainText(account.email);
});

test("answers the same for an unknown address and sends it nothing", async ({ page, request }) => {
  const account = await createVerifiedAccount(request);
  const unknownEmail = uniqueEmail();

  await page.goto("/forgot-password");
  const unknownAnswer = await requestLink(page, unknownEmail);
  await page.goto("/forgot-password");
  const knownAnswer = await requestLink(page, account.email);

  expect(unknownAnswer).toContain(
    `If there is an account for ${unknownEmail}, we have sent it a link to choose a new password.`,
  );
  expect(knownAnswer).toBe(unknownAnswer.replace(unknownEmail, account.email));

  // The unknown address was asked for first, so its email would have been on its way by now.
  await waitForMailedLink(request, account.email, "/reset-password");
  expect(await readMailTo(request, unknownEmail)).toEqual([]);
});

test("refuses a used link and leads to a new one", async ({ page, request }) => {
  const account = await createVerifiedAccount(request);
  await page.goto("/forgot-password");
  await requestLink(page, account.email);
  const link = await waitForMailedLink(request, account.email, "/reset-password");
  const data = { token: new URL(link).searchParams.get("token"), password: "second-password" };
  expect((await request.post(RESET_URL, { data })).status()).toBe(204);

  await page.goto(link);
  await saveNewPassword(page, "third-password");

  await expect(page.getByRole("heading", { name: "This link no longer works" })).toBeFocused();
  await expect(page.getByLabel("New password")).toBeHidden();
  await page.getByRole("link", { name: "Request a new link" }).click();
  await expect(page).toHaveURL("/forgot-password");
});

test("keeps the link usable until the password is saved", async ({ page, request }) => {
  const account = await createVerifiedAccount(request);
  await page.goto("/forgot-password");
  await requestLink(page, account.email);
  await page.goto(await waitForMailedLink(request, account.email, "/reset-password"));

  await saveNewPassword(page, "short");
  const password = page.getByLabel("New password");
  await expect(password).toHaveAccessibleDescription("Choose a password of 8 to 128 characters.");
  await expect(password).toBeFocused();

  await page.route(RESET_URL, (route) => route.abort());
  await saveNewPassword(page, "second-password");
  await expect(page.getByRole("main").getByRole("alert")).toContainText("could not be reached");

  await page.unroute(RESET_URL);
  await page.getByRole("button", { name: "Save new password" }).click();
  await expect(page).toHaveURL("/login");
});

test("takes the token out of the address, the history and storage", async ({ page }) => {
  const requests: Request[] = [];
  page.on("request", (request) => requests.push(request));

  await page.goto("/");
  await page.goto("/reset-password?token=not-a-real-token");
  await expect(page.getByLabel("New password")).toBeVisible();
  await expect(page).toHaveURL("/reset-password");

  const kept = await page.evaluate(() =>
    JSON.stringify([history.state, { ...localStorage }, { ...sessionStorage }, document.cookie]),
  );
  expect(kept).not.toContain("not-a-real-token");

  // Only opening the link itself sends the token, and no later request names it as its referrer.
  const sent = await Promise.all(
    requests.map(async (request) => request.url() + (await request.headerValue("referer"))),
  );
  expect(sent.filter((request) => request.includes("not-a-real-token"))).toHaveLength(1);

  // The page can no longer know the token after a reload, so it asks for the email again.
  await page.reload();
  await expect(page.getByRole("heading", { name: "Open your reset link again" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Request a new link" })).toBeVisible();

  await page.goBack();
  await expect(page).toHaveURL("/");
});

test("ends another account's session in this tab before returning to sign in", async ({
  page,
  request,
}) => {
  const [account, otherAccount] = await Promise.all([
    createVerifiedAccount(request),
    createVerifiedAccount(request),
  ]);
  await page.goto("/forgot-password");
  await requestLink(page, account.email);
  const link = new URL(await waitForMailedLink(request, account.email, "/reset-password"));

  // Follows the link inside the running application, because loading it anew would drop the session.
  await signIn(page, otherAccount);
  await page.evaluate((path) => {
    history.pushState({}, "", path);
    dispatchEvent(new PopStateEvent("popstate", { state: {} }));
  }, link.pathname + link.search);
  await saveNewPassword(page, "second-password");

  await expect(page).toHaveURL("/login");
  await expect(page.getByRole("main").getByRole("status")).toHaveText(
    "Your password is changed. Sign in with the new one.",
  );
});
