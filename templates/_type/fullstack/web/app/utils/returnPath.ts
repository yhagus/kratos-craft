const DEFAULT_PATH = "/dashboard";

/** The sign-in page, set to continue at `returnPath` afterwards. */
export function signInLocation(returnPath: string): { path: string; query: { redirect: string } } {
  return { path: "/login", query: { redirect: returnPath } };
}

/**
 * Where to continue after signing in. The value comes from the address bar, so anything that is not
 * a path in this application is ignored. Browsers read `//host` and `/\host` as another site.
 */
export function readReturnPath(redirect: unknown): string {
  if (typeof redirect !== "string" || !redirect.startsWith("/")) return DEFAULT_PATH;

  const url = URL.parse(redirect, window.location.origin);
  if (url?.origin !== window.location.origin || url.pathname.startsWith("//")) return DEFAULT_PATH;

  return url.pathname + url.search + url.hash;
}
