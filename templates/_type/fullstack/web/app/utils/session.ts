import type { components } from "../generated/api";
import type { ApiClient } from "./api";

/** Why the last session in this tab ended. "unconfirmed-sign-out" may have left it open on the API. */
export type SessionEnd = "sign-out" | "unconfirmed-sign-out" | "expired";

type SessionState =
  | { isSignedIn: true; accessToken: string }
  | { isSignedIn: false; endedBy?: SessionEnd };

export interface Session {
  readonly isSignedIn: ComputedRef<boolean>;
  readonly endedBy: ComputedRef<SessionEnd | undefined>;
  /** Throws what `unwrap` throws when the API refuses or cannot be reached. */
  signIn(credentials: components["schemas"]["v1LoginRequest"]): Promise<void>;
  /** Always ends the session in this tab, even when the API does not confirm it. */
  signOut(): Promise<void>;
}

const LOGOUT_PATH = "/api/v1/auth/logout";
const LOGOUT_TIMEOUT_MS = 10_000;

/**
 * Owns the access token. It exists only in this closure: never in storage, in a cookie or in the
 * returned object. Adds it to every request of `api`.
 */
export function createSession(api: ApiClient): Session {
  const state = shallowRef<SessionState>({ isSignedIn: false });

  function end(endedBy: SessionEnd): void {
    state.value = { isSignedIn: false, endedBy };
  }

  function authorization(): string | undefined {
    return state.value.isSignedIn ? `Bearer ${state.value.accessToken}` : undefined;
  }

  api.use({
    onRequest({ request }) {
      const header = authorization();
      if (header) request.headers.set("Authorization", header);
    },
    onResponse({ request, response, schemaPath }) {
      // signOut() handles its own refusal. A late refusal of an earlier token must not end the
      // session that replaced it.
      const isCurrentToken =
        state.value.isSignedIn && request.headers.get("Authorization") === authorization();
      if (response.status === 401 && isCurrentToken && schemaPath !== LOGOUT_PATH) end("expired");
    },
  });

  return {
    isSignedIn: computed(() => state.value.isSignedIn),
    endedBy: computed(() => (state.value.isSignedIn ? undefined : state.value.endedBy)),

    async signIn(credentials) {
      // The response also carries the refresh token. The browser already has it as an HttpOnly
      // cookie, so it is ignored here.
      const { accessToken } = await unwrap(api.POST("/api/v1/auth/login", { body: credentials }));
      state.value = { isSignedIn: true, accessToken };
    },

    async signOut() {
      try {
        await unwrap(api.POST(LOGOUT_PATH, { signal: AbortSignal.timeout(LOGOUT_TIMEOUT_MS) }));
        end("sign-out");
      } catch {
        // A 401 lands here too: an expired access token says nothing about the session itself.
        end("unconfirmed-sign-out");
      }
    },
  };
}
