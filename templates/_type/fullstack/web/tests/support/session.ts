import { expect } from "@playwright/test";
import type { Page } from "@playwright/test";

import type { Account } from "./accounts";
import { apiUrl } from "./environment";

export const REFRESH_URL = `${apiUrl}/api/v1/auth/refresh`;
export const PROFILE_URL = `${apiUrl}/api/v1/auth/me`;

export async function expectDashboardOf(page: Page, account: Account): Promise<void> {
  await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Your profile" })).toContainText(account.email);
}

export async function expectSignedOut(page: Page): Promise<void> {
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Dashboard" })).toBeHidden();
}

/** Expects the sign-in page now, after a reload and when the dashboard is opened directly. */
export async function expectSignedOutForGood(page: Page): Promise<void> {
  await expectSignedOut(page);
  await page.reload();
  await expectSignedOut(page);
  await page.goto("/dashboard");
  await expectSignedOut(page);
}
