import { expect, test } from "@playwright/test";
import type { Page } from "@playwright/test";

import {
  createUnverifiedAccount,
  createVerifiedAccount,
  newAccount,
  uniqueEmail,
} from "./support/accounts";
import { apiUrl, webUrl } from "./support/environment";
import { waitForMailedLink } from "./support/mail";
import { submitRegistrationForm } from "./support/register";
import { expectDashboardOf, expectSignedOutForGood } from "./support/session";
import { signIn, submitSignInForm } from "./support/signIn";

const VERIFY_URL = `${apiUrl}/api/v1/auth/email/verify`;
const RESEND_URL = `${apiUrl}/api/v1/auth/email/resend`;

/** Asks for a new link on the verification page, which must be offering one. */
async function requestLink(page: Page, email: string): Promise<void> {
  await page.getByLabel("Email").fill(email);
  await page.getByRole("button", { name: "Send a new link" }).click();
}

test("registers, verifies through a newly requested link and signs in", async ({
  page,
  request,
}) => {
  const account = newAccount();
  await page.goto("/login");
  await page.getByRole("link", { name: "Create an account" }).click();
  await expect(page.getByRole("heading", { name: "Create an account" })).toBeVisible();
  await submitRegistrationForm(page, account);

  await expect(page).toHaveURL("/login");
  const main = page.getByRole("main");
  await expect(main.getByRole("status")).toHaveText(
    "Your account is created. Sign in to continue. If your email address has to be verified first, we have sent you a link.",
  );
  const firstLink = await waitForMailedLink(request, account.email, "/verify-email");

  await submitSignInForm(page, account);
  await expect(main.getByRole("alert")).toContainText("Verify your email address first.");
  await page.getByRole("button", { name: "Send a new link" }).click();
  await expect(main).toContainText(
    `If ${account.email} still has to be verified, we have sent it a new link.`,
  );

  await page.goto(await waitForMailedLink(request, account.email, "/verify-email", firstLink));
  await page.getByRole("button", { name: "Verify email address" }).click();
  await expect(page).toHaveURL("/login");
  await expect(main.getByRole("status")).toHaveText(
    "Your email address is verified. Sign in to continue.",
  );

  await submitSignInForm(page, account);
  await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
  const profile = page.getByRole("region", { name: "Your profile" });
  await expect(profile.getByRole("definition")).toHaveText([
    "Grace Hopper",
    account.email,
    "Yes",
    "user",
    /\d{4}$/,
  ]);
});

test("starts no session when registering, also after a reload", async ({ page, context }) => {
  await page.goto("/register");
  await submitRegistrationForm(page, newAccount());
  await expect(page).toHaveURL("/login");

  expect(await context.cookies()).toEqual([]);
  await expectSignedOutForGood(page);
});

test("keeps the session that another tab started while registering", async ({
  page,
  context,
  request,
}) => {
  const [account, otherAccount] = [newAccount(), await createVerifiedAccount(request)];
  await page.goto("/register");
  await signIn(await context.newPage(), otherAccount);
  await expect(page.getByRole("link", { name: "Dashboard" })).toBeVisible();

  await submitRegistrationForm(page, account);
  await expect(page.getByRole("heading", { name: "Your account is created" })).toBeFocused();
  await expect(page.getByRole("main")).toContainText("You are still signed in to another account.");
  await waitForMailedLink(request, account.email, "/verify-email");

  await page.getByRole("link", { name: "Go to the dashboard" }).click();
  await expectDashboardOf(page, otherAccount);
  await page.reload();
  await expectDashboardOf(page, otherAccount);
});

test("names the registration fields to correct and moves to the first one", async ({ page }) => {
  await page.goto("/register");
  await submitRegistrationForm(page, { name: " ", email: "not-an-email", password: "short" });

  const name = page.getByLabel("Name");
  await expect(name).toHaveAccessibleDescription("Enter your name.");
  await expect(name).toBeFocused();
  await expect(page.getByLabel("Email")).toHaveAccessibleDescription(
    "Enter a valid email address, such as name@example.com.",
  );
  await expect(page.getByLabel("Password")).toHaveAccessibleDescription(
    "Choose a password of 8 to 128 characters.",
  );
});

test("says that an address already has an account", async ({ page, request }) => {
  const account = await createUnverifiedAccount(request);

  await page.goto("/register");
  await submitRegistrationForm(page, account);

  const email = page.getByLabel("Email");
  await expect(email).toHaveAccessibleDescription(
    "An account with this email address already exists. Sign in, or enter another address.",
  );
  await expect(email).toBeFocused();
  await expect(page).toHaveURL("/register");
});

test("uses the link once, and only when the visitor confirms", async ({ page, request }) => {
  const account = await createUnverifiedAccount(request);
  const link = await waitForMailedLink(request, account.email, "/verify-email");
  const verifications: string[] = [];
  page.on("request", (sent) => {
    if (sent.url() === VERIFY_URL && sent.method() === "POST") verifications.push(sent.url());
  });

  // A mail scanner opens the link too, before the visitor does.
  await page.goto(link);
  await expect(page.getByRole("button", { name: "Verify email address" })).toBeVisible();
  await page.goto(link);
  await page.getByRole("button", { name: "Verify email address" }).dblclick();

  await expect(page).toHaveURL("/login");
  expect(verifications).toHaveLength(1);
});

test("explains a used link and answers the same for every address", async ({ page, request }) => {
  const account = await createUnverifiedAccount(request);
  const link = await waitForMailedLink(request, account.email, "/verify-email");
  const data = { token: new URL(link).searchParams.get("token") };
  expect((await request.post(VERIFY_URL, { data })).status()).toBe(204);

  await page.goto(link);
  await page.getByRole("button", { name: "Verify email address" }).click();
  await expect(page.getByRole("heading", { name: "This link no longer works" })).toBeFocused();

  const main = page.getByRole("main");
  await requestLink(page, account.email);
  await expect(main).toContainText(
    `If ${account.email} still has to be verified, we have sent it a new link.`,
  );
  const knownAnswer = await main.innerText();
  await page.getByRole("button", { name: "Try again" }).click();

  const unknownEmail = uniqueEmail();
  await requestLink(page, unknownEmail);
  await expect(main).toContainText(unknownEmail);
  expect(await main.innerText()).toBe(knownAnswer.replace(account.email, unknownEmail));

  await page.getByRole("link", { name: "Back to sign in" }).click();
  await expect(page).toHaveURL("/login");
});

test("offers a new link when the address has no token or a wrong one", async ({
  page,
  request,
}) => {
  const account = await createUnverifiedAccount(request);
  const firstLink = await waitForMailedLink(request, account.email, "/verify-email");

  await page.goto("/verify-email?token=not-a-real-token");
  await page.getByRole("button", { name: "Verify email address" }).click();
  await expect(page.getByRole("heading", { name: "This link no longer works" })).toBeVisible();

  await page.goto("/verify-email");
  await expect(
    page.getByRole("heading", { name: "Open your verification link again" }),
  ).toBeVisible();
  await requestLink(page, "not-an-email");
  await expect(page.getByLabel("Email")).toHaveAccessibleDescription(/^Enter a valid email/);
  await requestLink(page, account.email);
  await waitForMailedLink(request, account.email, "/verify-email", firstLink);
});

test("says why a new link could not be requested", async ({ page, request }) => {
  const account = await createUnverifiedAccount(request);
  await page.goto("/login");
  await submitSignInForm(page, account);
  const problem = page.getByRole("main").getByRole("alert").last();
  const sendButton = page.getByRole("button", { name: "Send a new link" });

  await page.route(RESEND_URL, (route) => route.abort());
  await sendButton.click();
  await expect(problem).toContainText("The server could not be reached.");

  // Reaching the real limit would also block the other tests, which share this address.
  await page.route(RESEND_URL, (route) =>
    route.fulfill({
      status: 429,
      headers: {
        "Access-Control-Allow-Origin": webUrl,
        "Access-Control-Allow-Credentials": "true",
      },
      json: { statusCode: 429, errorCode: "RATE_LIMITED", message: "Too Many Requests" },
    }),
  );
  await sendButton.click();
  await expect(problem).toContainText("Too many attempts. Wait a few minutes and try again.");
});

test("keeps another account's session when verifying an address", async ({ page, request }) => {
  const [account, otherAccount] = await Promise.all([
    createUnverifiedAccount(request),
    createVerifiedAccount(request),
  ]);
  const link = await waitForMailedLink(request, account.email, "/verify-email");

  await signIn(page, otherAccount);
  await page.goto(link);
  await page.getByRole("button", { name: "Verify email address" }).click();

  await expect(page.getByRole("heading", { name: "Your email address is verified" })).toBeFocused();
  await page.getByRole("link", { name: "Go to the dashboard" }).click();
  await expectDashboardOf(page, otherAccount);
});
