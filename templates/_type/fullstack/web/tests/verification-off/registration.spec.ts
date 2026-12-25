import { expect, test } from "@playwright/test";

import { newAccount } from "../support/accounts";
import { submitRegistrationForm } from "../support/register";
import { submitSignInForm } from "../support/signIn";

test("signs a new user in at once, without an email", async ({ page }) => {
  const account = newAccount();

  await page.goto("/register");
  await submitRegistrationForm(page, account);
  await expect(page).toHaveURL("/login");
  await submitSignInForm(page, account);

  await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
  const profile = page.getByRole("region", { name: "Your profile" });
  await expect(profile.getByRole("definition")).toHaveText([
    "Grace Hopper",
    account.email,
    "No",
    "user",
    /\d{4}$/,
  ]);
});
