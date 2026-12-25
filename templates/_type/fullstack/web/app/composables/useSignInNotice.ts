/** What the visitor has just finished on another page. */
export type SignInNotice = "account-created" | "email-verified" | "password-reset";

/** Set it before going to the sign-in page, which confirms it once. */
export function useSignInNotice(): Ref<SignInNotice | undefined> {
  return useState<SignInNotice | undefined>("sign-in-notice", () => undefined);
}
