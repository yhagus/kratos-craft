/** Provides the shared API client as `$api`. */
export default defineNuxtPlugin({
  name: "api",
  setup() {
    const { apiBaseUrl } = useRuntimeConfig().public;

    // The client sends no access token. Whatever owns the session adds one with `$api.use()`.
    return { provide: { api: createApiClient(apiBaseUrl) } };
  },
});
