/**
 * Provides the shared API client as `$api` and the session, which signs its requests, as `$session`.
 * Restores the session first, so that no page or route guard sees a signed-in user as signed out.
 */
export default defineNuxtPlugin({
  name: "api",
  async setup() {
    const { apiBaseUrl } = useRuntimeConfig().public;
    const { session, restore, fetchWithSession } = createSession(createApiClient(apiBaseUrl));
    await restore();

    return { provide: { api: createApiClient(apiBaseUrl, fetchWithSession), session } };
  },
});
