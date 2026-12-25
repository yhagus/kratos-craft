/**
 * The running application under test. Whoever starts it also sets these variables, so a missing one
 * stops the run instead of quietly testing something else.
 */
const VARIABLES = [
  "E2E_WEB_URL",
  "E2E_API_URL",
  "E2E_MAILPIT_URL",
  "E2E_ADMIN_EMAIL",
  "E2E_ADMIN_PASSWORD",
] as const;

const missing = VARIABLES.filter((name) => !process.env[name]);
if (missing.length > 0) {
  throw new Error(`Set ${missing.join(", ")} before running the browser tests. See web/README.md.`);
}

function read(name: (typeof VARIABLES)[number]): string {
  return process.env[name] ?? "";
}

export const webUrl = read("E2E_WEB_URL");
export const apiUrl = read("E2E_API_URL");
export const mailpitUrl = read("E2E_MAILPIT_URL");

export type Credentials = { email: string; password: string };

/** The account that `make db-seed` creates. Tests share it, so they must not change it. */
export const administrator: Credentials = {
  email: read("E2E_ADMIN_EMAIL"),
  password: read("E2E_ADMIN_PASSWORD"),
};
