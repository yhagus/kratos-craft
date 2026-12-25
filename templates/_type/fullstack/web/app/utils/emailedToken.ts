// Held in memory only: storage and `useState`, which Nuxt can copy to storage, would outlive the page.
let heldToken: string | undefined;

/** Keeps the token of an emailed link for the page it opens. Anything but one token counts as none. */
export function holdEmailedToken(token: unknown): void {
  heldToken = typeof token === "string" && token !== "" ? token : undefined;
}

/** Hands the held token over once. `undefined` after a reload, or when the link had none. */
export function takeEmailedToken(): string | undefined {
  const token = heldToken;
  heldToken = undefined;
  return token;
}
