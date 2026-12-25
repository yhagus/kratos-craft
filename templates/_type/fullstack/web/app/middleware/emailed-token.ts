/**
 * Moves the token of an emailed link out of the address, for a page that calls `takeEmailedToken()`.
 * This runs before the page loads, so the token never reaches the page's address or the history.
 */
export default defineNuxtRouteMiddleware((to) => {
  if (!("token" in to.query)) return;

  const { token, ...query } = to.query;
  holdEmailedToken(token);
  return navigateTo({ path: to.path, query, hash: to.hash }, { replace: true });
});
