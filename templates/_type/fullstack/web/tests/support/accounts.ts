import { randomUUID } from "node:crypto";

import { expect, request } from "@playwright/test";

import type { components } from "../../app/generated/api";
import { administrator, apiUrl } from "./environment";
import type { Credentials } from "./environment";

export type Account = Credentials & { name: string };

/** Creates a verified account that only the calling test uses, so its sessions can be revoked. */
export async function createAccount(name = "Ada Lovelace"): Promise<Account> {
  const account = {
    name,
    email: `${randomUUID()}@acme.internal`,
    password: "correct-horse-battery",
  };

  const api = await signInElsewhere(administrator);
  const response = await api.post("users", { data: { ...account, emailVerified: true } });
  expect(response.status()).toBe(201);
  return account;
}

/** Ends every session of the account from outside the browser under test. */
export async function revokeSessions(account: Credentials): Promise<void> {
  const api = await signInElsewhere(account);
  expect((await api.delete("auth/sessions")).status()).toBe(204);
  expect((await api.post("auth/logout")).status()).toBe(204);
}

/** How many sessions of the account the API accepts. */
export async function countSessions(account: Credentials): Promise<number> {
  const api = await signInElsewhere(account);
  const sessions: components["schemas"]["v1SessionView"][] = await (
    await api.get("auth/sessions")
  ).json();
  expect((await api.post("auth/logout")).status()).toBe(204);

  return sessions.filter((session) => !session.current).length;
}

/** Signs in over the public API, without the browser. Paths are relative to `/api/v1/`. */
async function signInElsewhere({ email, password }: Credentials) {
  const baseURL = `${apiUrl}/api/v1/`;
  const anonymous = await request.newContext({ baseURL });
  const response = await anonymous.post("auth/login", { data: { email, password } });
  expect(response.status()).toBe(200);
  const { accessToken }: components["schemas"]["v1LoginResponse"] = await response.json();

  const headers = { Authorization: `Bearer ${accessToken}` };
  return request.newContext({ baseURL, extraHTTPHeaders: headers });
}
