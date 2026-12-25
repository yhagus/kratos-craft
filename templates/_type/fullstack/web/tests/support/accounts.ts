import { randomUUID } from "node:crypto";

import { expect } from "@playwright/test";
import type { APIRequestContext } from "@playwright/test";

import type { components } from "../../app/generated/api";
import { apiUrl } from "./environment";
import type { Credentials } from "./environment";
import { waitForMailedLink } from "./mail";

const SESSIONS_URL = `${apiUrl}/api/v1/auth/sessions`;
const LOGOUT_URL = `${apiUrl}/api/v1/auth/logout`;

export type Account = Credentials & { name: string };

/** An address that no other test uses. Nothing is registered with it yet. */
export function uniqueEmail(): string {
  return `user-${randomUUID()}@example.test`;
}

/** An account of the test's own. It does not exist until the test registers it. */
export function newAccount(): Account {
  return { name: "Grace Hopper", email: uniqueEmail(), password: "first-password" };
}

/** Registers an account of the test's own through the API. Its email address is not verified. */
export async function createUnverifiedAccount(request: APIRequestContext): Promise<Account> {
  const account = newAccount();
  const registration = await request.post(`${apiUrl}/api/v1/auth/register`, { data: account });
  expect(registration.status()).toBe(201);

  return account;
}

/** Registers an account of the test's own through the API and verifies its email address. */
export async function createVerifiedAccount(request: APIRequestContext): Promise<Account> {
  const account = await createUnverifiedAccount(request);

  const link = await waitForMailedLink(request, account.email, "/verify-email");
  const verification = await request.post(`${apiUrl}/api/v1/auth/email/verify`, {
    data: { token: new URL(link).searchParams.get("token") },
  });
  expect(verification.status()).toBe(204);

  return account;
}

/** Ends every session of the account from outside the browser under test. */
export async function revokeSessions(
  request: APIRequestContext,
  account: Credentials,
): Promise<void> {
  const headers = await signInElsewhere(request, account);
  expect((await request.delete(SESSIONS_URL, { headers })).status()).toBe(204);
  expect((await request.post(LOGOUT_URL, { headers })).status()).toBe(204);
}

/** How many sessions of the account the API still accepts. */
export async function countSessions(
  request: APIRequestContext,
  account: Credentials,
): Promise<number> {
  const headers = await signInElsewhere(request, account);
  const response = await request.get(SESSIONS_URL, { headers });
  const sessions: components["schemas"]["v1SessionView"][] = await response.json();
  expect((await request.post(LOGOUT_URL, { headers })).status()).toBe(204);

  return sessions.filter((session) => !session.current).length;
}

/** Starts a second session through the API, as another device would, and returns its headers. */
async function signInElsewhere(
  request: APIRequestContext,
  { email, password }: Credentials,
): Promise<{ Authorization: string }> {
  const response = await request.post(`${apiUrl}/api/v1/auth/login`, { data: { email, password } });
  expect(response.status()).toBe(200);
  const { accessToken }: components["schemas"]["v1LoginResponse"] = await response.json();

  return { Authorization: `Bearer ${accessToken}` };
}
