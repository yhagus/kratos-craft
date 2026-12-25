import type { Page } from "@playwright/test";

import type { Account } from "./accounts";

/** Fills in and submits the form on the registration page, which must be open. */
export async function submitRegistrationForm(
  page: Page,
  { name, email, password }: Account,
): Promise<void> {
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Create account" }).click();
}
