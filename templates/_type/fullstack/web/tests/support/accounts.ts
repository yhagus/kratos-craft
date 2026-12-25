import { randomUUID } from "node:crypto";

import { expect } from "@playwright/test";
import type { APIRequestContext } from "@playwright/test";

import { apiUrl } from "./environment";
import type { Credentials } from "./environment";
import { waitForMailedLink } from "./mail";

export type Account = Credentials & { name: string };

/** An address that no other test uses. Nothing is registered with it yet. */
export function uniqueEmail(): string {
  return `user-${randomUUID()}@example.test`;
}

/** Registers an account of the test's own through the API and verifies its email address. */
export async function createVerifiedAccount(request: APIRequestContext): Promise<Account> {
  const account = { name: "Grace Hopper", email: uniqueEmail(), password: "first-password" };
  const registration = await request.post(`${apiUrl}/api/v1/auth/register`, { data: account });
  expect(registration.status()).toBe(201);

  const link = await waitForMailedLink(request, account.email, "/verify-email");
  const verification = await request.post(`${apiUrl}/api/v1/auth/email/verify`, {
    data: { token: new URL(link).searchParams.get("token") },
  });
  expect(verification.status()).toBe(204);

  return account;
}
