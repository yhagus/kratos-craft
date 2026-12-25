/** Provides the shared API client as `$api` and this tab's session, which signs its requests, as `$session`. */
export default defineNuxtPlugin({
  name: "api",
  setup() {
    const { apiBaseUrl } = useRuntimeConfig().public;
    const api = createApiClient(apiBaseUrl);

    return { provide: { api, session: createSession(api) } };
  },
});
