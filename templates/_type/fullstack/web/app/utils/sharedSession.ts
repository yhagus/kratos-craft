/**
 * What the tabs of this browser share about its session. They already share the refresh cookie, which
 * no script can read. Everything here is in local storage, so it must never include a credential.
 */

/** Why the last session ended. "unconfirmed-sign-out" may have left it open on the API. */
export type SessionEnd = "sign-out" | "unconfirmed-sign-out" | "expired";

/** `id` is made up by the tab that signs in. It tells one sign-in from the next. */
export interface SessionRecord {
  id: string;
  status: "open" | SessionEnd;
}

const RECORD_KEY = "session";
const REFRESH_STARTED_KEY = "session-refresh-started";
const LOCK_NAME = "session";

const STATUSES: readonly unknown[] = [
  "open",
  "sign-out",
  "unconfirmed-sign-out",
  "expired",
] satisfies SessionRecord["status"][];

const ABANDONED_REFRESH_LIMIT_MS = 2_000;
const ABANDONED_REFRESH_CHECK_MS = 50;

export function readSessionRecord(): SessionRecord | undefined {
  const text = readItem(RECORD_KEY);
  if (!text) return undefined;

  try {
    const value: unknown = JSON.parse(text);
    return isSessionRecord(value) ? value : undefined;
  } catch {
    return undefined;
  }
}

/** The other tabs learn about it through `onSessionRecordChange`. */
export function writeSessionRecord({ id, status }: SessionRecord): void {
  writeItem(RECORD_KEY, JSON.stringify({ id, status }));
}

/** Calls `listener` after another tab wrote the record, or may have done so unnoticed. */
export function onSessionRecordChange(listener: () => void): void {
  window.addEventListener("storage", (event) => {
    if (event.key === RECORD_KEY) listener();
  });
  // A page that the back button brings back from memory was not told what changed meanwhile.
  window.addEventListener("pageshow", (event) => {
    if (event.persisted) listener();
  });
}

/**
 * Runs `task` while no other tab signs in, signs out or refreshes, so that each of these uses the
 * cookie the previous one left behind. `signal` gives up waiting for the turn.
 *
 * Browsers have locks only on HTTPS and localhost. Elsewhere, tabs that act in the same instant can
 * use the same cookie. The API then closes the session and the user has to sign in again.
 */
export async function takeSessionTurn<Result>(
  task: () => Promise<Result>,
  signal?: AbortSignal,
): Promise<Result> {
  async function run(): Promise<Result> {
    await waitForAbandonedRefresh();
    return task();
  }

  if (!("locks" in navigator)) return run();
  return navigator.locks.request(LOCK_NAME, { signal }, run);
}

/**
 * Notes that a refresh is under way until `send` returns an answer. The note stays behind when the tab
 * is closed, and also when `send` throws: a reload makes it throw although the request goes on.
 */
export async function trackRefresh<Answer>(send: () => Promise<Answer>): Promise<Answer> {
  writeItem(REFRESH_STARTED_KEY, String(Date.now()));
  const answer = await send();
  removeItem(REFRESH_STARTED_KEY);
  return answer;
}

/**
 * A tab that is closed or reloaded while it refreshes gives up its turn, but its request goes on and
 * replaces the cookie. This gives that answer time to arrive before the old cookie is used again.
 */
async function waitForAbandonedRefresh(): Promise<void> {
  while (isRefreshUnderWay()) {
    await new Promise((resolve) => setTimeout(resolve, ABANDONED_REFRESH_CHECK_MS));
  }
}

function isRefreshUnderWay(): boolean {
  const startedAt = readItem(REFRESH_STARTED_KEY);
  if (!startedAt) return false;

  const age = Date.now() - Number(startedAt);
  return age >= 0 && age < ABANDONED_REFRESH_LIMIT_MS;
}

function isSessionRecord(value: unknown): value is SessionRecord {
  return (
    typeof value === "object" &&
    value !== null &&
    "id" in value &&
    typeof value.id === "string" &&
    "status" in value &&
    STATUSES.includes(value.status)
  );
}

// Storage throws when the browser blocks site data. The refresh cookie is blocked along with it, so
// there is nothing to coordinate: the session then lasts as long as its access token.

function readItem(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function writeItem(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {
    // See above.
  }
}

function removeItem(key: string): void {
  try {
    localStorage.removeItem(key);
  } catch {
    // See above.
  }
}
