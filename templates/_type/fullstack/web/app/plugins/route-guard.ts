declare module "#app" {
  interface PageMeta {
    /** Send visitors who are not signed in to the sign-in page. */
    requiresSession?: boolean;
  }
}

/** Keeps pages with `requiresSession` closed to signed-out visitors, on entry and while open. */
export default defineNuxtPlugin({
  name: "route-guard",
  dependsOn: ["api"],
  setup(nuxtApp) {
    const { isSignedIn, endedBy } = nuxtApp.$session;
    const router = useRouter();

    addRouteMiddleware(
      "session",
      (to) => {
        if (to.meta.requiresSession && !isSignedIn.value) return signInLocation(to.fullPath);
      },
      { global: true },
    );

    watch(isSignedIn, async () => {
      const { meta, fullPath } = router.currentRoute.value;
      if (isSignedIn.value || !meta.requiresSession) return;

      // Someone who signed out has finished here. Anyone else continues where they were.
      const isExpired = endedBy.value === "expired";
      await router.replace(isExpired ? signInLocation(fullPath) : "/login");
    });
  },
});
