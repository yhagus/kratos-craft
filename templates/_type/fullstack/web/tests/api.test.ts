// Runs the shared client against a real API: start it, seed it, then run `pnpm test:api`.
import assert from "node:assert/strict";
import { test } from "node:test";

import { ApiError, createApiClient, unwrap } from "../app/utils/api.ts";

const { NUXT_PUBLIC_API_BASE_URL, SEED_ADMIN_EMAIL, SEED_ADMIN_PASSWORD } = process.env;
assert.ok(SEED_ADMIN_EMAIL && SEED_ADMIN_PASSWORD, "Set the seeded administrator's credentials.");

const apiBaseUrl = NUXT_PUBLIC_API_BASE_URL ?? "http://localhost:8000";
const administrator = { email: SEED_ADMIN_EMAIL, password: SEED_ADMIN_PASSWORD };

test("reads the signed-in profile until the session ends", async () => {
  const api = createApiClient(apiBaseUrl);
  const { accessToken } = await unwrap(api.POST("/api/v1/auth/login", { body: administrator }));
  api.use({
    onRequest({ request }) {
      request.headers.set("Authorization", `Bearer ${accessToken}`);
    },
  });

  const profile = await unwrap(api.GET("/api/v1/auth/me"));

  assert.equal(profile.email, SEED_ADMIN_EMAIL);
  assert.equal(profile.emailVerified, true);
  assert.deepEqual(
    profile.roles.map((role) => role.name),
    ["admin"],
  );

  assert.equal(await unwrap(api.POST("/api/v1/auth/logout")), undefined);
  await assert.rejects(unwrap(api.GET("/api/v1/auth/me")), { errorCode: "AUTH_UNAUTHENTICATED" });
});

test("reports a request without an access token as an ApiError", async () => {
  const api = createApiClient(apiBaseUrl);

  await assert.rejects(unwrap(api.GET("/api/v1/auth/me")), (error) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.status, 401);
    assert.equal(error.errorCode, "AUTH_UNAUTHENTICATED");
    return true;
  });
});

test("names each field that failed validation", async () => {
  const api = createApiClient(apiBaseUrl);
  const body = { email: "not-an-email", password: "" };

  await assert.rejects(unwrap(api.POST("/api/v1/auth/login", { body })), (error) => {
    assert.ok(error instanceof ApiError);
    assert.equal(error.errorCode, "VALIDATION_FAILED");
    assert.deepEqual(
      error.details.map((detail) => detail.field),
      ["email", "password"],
    );
    return true;
  });
});
