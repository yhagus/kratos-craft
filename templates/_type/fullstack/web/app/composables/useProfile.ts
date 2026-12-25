/** Loads the signed-in user's profile. When the API refuses, `error.value.cause` is an `ApiError`. */
export function useProfile() {
  const { $api } = useNuxtApp();

  return useAsyncData("profile", () => unwrap($api.GET("/api/v1/auth/me")));
}
