import type { components } from "../generated/api";
import type { ApiClient } from "./api";
import type { SessionEnd } from "./sharedSession";

/**
 * This tab's view of the session named `id`. Signed in without an access token means that the session
 * is open as far as this tab knows, and that the next request has to fetch a token first.
 */
type TabState =
  | { isSignedIn: true; id: string; accessToken?: string }
  | { isSignedIn: false; id?: string; endedBy?: SessionEnd };

export interface Session {
  readonly isSignedIn: ComputedRef<boolean>;
  readonly endedBy: ComputedRef<SessionEnd | undefined>;
  /** Throws what `unwrap` throws when the API refuses or cannot be reached. */
  signIn(credentials: components["schemas"]["v1LoginRequest"]): Promise<void>;
  /**
   * Always ends the session in every tab, even when the API does not confirm it. A sign-in that
   * another tab finishes in the meantime is a new session, which this tab then takes over.
   */
  signOut(): Promise<void>;
}

interface SessionParts {
  session: Session;
  /** Picks up the session that the refresh cookie belongs to, if any. Never throws. */
  restore(): Promise<void>;
  /**
   * `fetch` with the access token. When the token has expired, it gets a new one and sends the
   * request once more. Throws when that fails for any reason but a refusal.
   */
  fetchWithSession(request: Request): Promise<Response>;
}

const LOGOUT_PATH = "/api/v1/auth/logout";
const SIGN_OUT_LIMIT_MS = 10_000;

// Giving up on a refresh can lose the new cookie, so the request gets far more time than the API
// takes at most (REQUEST_TIMEOUT). Whoever waits for its result is released earlier.
const ANSWER_LIMIT_MS = 30_000;
const RENEWAL_PATIENCE_MS = 10_000;

/**
 * Owns the access token. It exists only in this closure: never in storage, in a cookie or in the
 * returned objects.
 *
 * Every sign-in gives the session a new id, and the shared record says whether that session is still
 * open. An answer counts only if the record is the same as when its request was sent, so one that
 * arrives after the session ended or was replaced changes nothing, however late it is.
 *
 * `authApi` is a client without `fetchWithSession`.
 */
export function createSession(authApi: ApiClient): SessionParts {
  const state = shallowRef<TabState>({ isSignedIn: false });
  let renewal: Promise<void> | undefined;

  onSessionRecordChange(followRecord);

  /** Brings this tab in line with what another tab, or this one, recorded. */
  function followRecord(): void {
    const record = readSessionRecord();
    if (!record) return;
    const tab = state.value;

    if (record.status !== "open") {
      if (tab.isSignedIn || tab.id === record.id) {
        state.value = { isSignedIn: false, id: record.id, endedBy: record.status };
      }
      return;
    }

    if (tab.isSignedIn && tab.id === record.id) return;
    state.value = { isSignedIn: true, id: record.id };
    // Another sign-in replaced the session, perhaps of another user. A reload is the only way to
    // drop everything the pages loaded for the previous one.
    if (tab.isSignedIn) window.location.reload();
  }

  /** Gets a new access token, or ends the session when the API refuses. Throws when it does neither. */
  async function renew(): Promise<void> {
    renewal ??= takeSessionTurn(renewInTurn).finally(() => {
      renewal = undefined;
    });
    await Promise.race([renewal, rejectAfter(RENEWAL_PATIENCE_MS)]);
  }

  async function renewInTurn(): Promise<void> {
    followRecord();
    const before = readSessionRecord();
    if (before && before.status !== "open") return;

    const accessToken = await refreshAccessToken(AbortSignal.timeout(ANSWER_LIMIT_MS));

    const after = readSessionRecord();
    if (after?.id !== before?.id || after?.status !== before?.status) return followRecord();

    const id = before?.id ?? createSessionId();
    if (!accessToken) {
      writeSessionRecord({ id, status: "expired" });
      return followRecord();
    }
    state.value = { isSignedIn: true, id, accessToken };
    // Never writes "open" over an existing record: another tab may have ended the session a moment
    // ago, and the browser can take a while to show that here.
    if (!before) writeSessionRecord({ id, status: "open" });
  }

  /** Returns `undefined` when the API refuses the refresh cookie. Needs the turn. */
  async function refreshAccessToken(signal: AbortSignal): Promise<string | undefined> {
    try {
      const { accessToken } = await unwrap(
        trackRefresh(() =>
          // `keepalive` lets the answer deliver its cookie after this tab is closed or reloaded.
          authApi.POST("/api/v1/auth/refresh", { body: {}, keepalive: true, signal }),
        ),
      );
      return accessToken;
    } catch (error) {
      if (isRefusal(error, "AUTH_INVALID_REFRESH_TOKEN")) return undefined;
      throw error;
    }
  }

  async function fetchWithSession(request: Request): Promise<Response> {
    followRecord();
    const tab = state.value;
    if (!tab.isSignedIn) return fetch(request);

    // Sending a request uses up its body, so the copy is made first.
    const secondRequest = request.clone();
    const refusal = tab.accessToken ? await send(request, tab.accessToken) : undefined;
    if (refusal && refusal.status !== 401) return refusal;

    // Another request may have renewed the token while this one was on its way.
    if (state.value.isSignedIn && state.value.accessToken === tab.accessToken) await renew();

    const renewed = state.value;
    const isSameSession = renewed.isSignedIn && renewed.id === tab.id;
    if (isSameSession && renewed.accessToken) return send(secondRequest, renewed.accessToken);
    return refusal ?? fetch(secondRequest);
  }

  /** Closes the session on the API. Throws when it may still be open. Needs the turn. */
  async function closeSession(accessToken: string | undefined, signal: AbortSignal): Promise<void> {
    if (accessToken && (await logOut(accessToken, signal))) return;

    const renewedToken = await refreshAccessToken(signal);
    // The API refuses the cookie of a closed session.
    if (!renewedToken) return;
    if (!(await logOut(renewedToken, signal))) throw new Error("The API refused to log out.");
  }

  /** Returns `false` when the API refuses the access token. */
  async function logOut(accessToken: string, signal: AbortSignal): Promise<boolean> {
    const headers = { Authorization: `Bearer ${accessToken}` };
    try {
      await unwrap(authApi.POST(LOGOUT_PATH, { headers, signal }));
      return true;
    } catch (error) {
      if (isRefusal(error, "AUTH_UNAUTHENTICATED")) return false;
      throw error;
    }
  }

  const session: Session = {
    isSignedIn: computed(() => state.value.isSignedIn),
    endedBy: computed(() => (state.value.isSignedIn ? undefined : state.value.endedBy)),

    async signIn(credentials) {
      await takeSessionTurn(async () => {
        // The response also carries the refresh token. The browser already has it as an HttpOnly
        // cookie, so it is ignored here.
        const signal = AbortSignal.timeout(ANSWER_LIMIT_MS);
        const { accessToken } = await unwrap(
          authApi.POST("/api/v1/auth/login", { body: credentials, signal }),
        );
        const id = createSessionId();
        state.value = { isSignedIn: true, id, accessToken };
        writeSessionRecord({ id, status: "open" });
      });
    },

    async signOut() {
      const tab = state.value;
      if (!tab.isSignedIn) return;
      const signal = AbortSignal.timeout(SIGN_OUT_LIMIT_MS);
      let endedBy: SessionEnd = "unconfirmed-sign-out";

      // Recorded before the API is asked, so that the session stays closed in this browser even if
      // this tab is closed now or the API never answers. Its cookie may then still be valid.
      writeSessionRecord({ id: tab.id, status: endedBy });
      try {
        await takeSessionTurn(async () => {
          // Logging out would remove the cookie of a sign-in that finished in the meantime.
          if (isReplaced(tab.id)) return;
          await closeSession(tab.accessToken, signal);
          endedBy = "sign-out";
          writeSessionRecord({ id: tab.id, status: endedBy });
        }, signal);
      } catch {
        // The record already says that the API did not confirm it.
      }
      if (isReplaced(tab.id)) return followRecord();
      state.value = { isSignedIn: false, id: tab.id, endedBy };
    },
  };

  return {
    session,
    fetchWithSession,
    async restore() {
      followRecord();
      try {
        await renew();
      } catch {
        // The API gave no verdict, which is no reason to sign anyone out. If the record says that
        // the session is open, the pages ask again and explain the problem.
      }
    },
  };
}

/** Whether a later sign-in, in any tab, took the place of session `id`. */
function isReplaced(id: string): boolean {
  const record = readSessionRecord();
  return record !== undefined && record.id !== id;
}

/** `crypto.randomUUID` would need HTTPS. Nobody can use this id to get access, so it may be guessed. */
function createSessionId(): string {
  return `${Date.now()}-${Math.random()}`;
}

function send(request: Request, accessToken: string): Promise<Response> {
  request.headers.set("Authorization", `Bearer ${accessToken}`);
  return fetch(request);
}

function isRefusal(error: unknown, errorCode: ApiErrorCode): boolean {
  return error instanceof ApiError && error.errorCode === errorCode;
}

function rejectAfter(milliseconds: number): Promise<never> {
  return new Promise((_, reject) => {
    setTimeout(() => reject(new Error("The API did not answer in time.")), milliseconds);
  });
}
