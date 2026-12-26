# Web application

A client-rendered Nuxt application. It has its own dependencies and builds to static files, separately from the Go API.

## Setup

Use the Node.js version in `.nvmrc` and pnpm 12.30.1. Older pnpm releases may fail to switch to it on their own, so install it first:

```sh
npm install --global pnpm@12.30.1
```

Then, in this directory:

```sh
pnpm install --frozen-lockfile
pnpm dev
```

Open http://localhost:3000.

## Commands

| Command             | Purpose                                                                        |
| ------------------- | ------------------------------------------------------------------------------ |
| `pnpm dev`          | Start the development server on port 3000.                                     |
| `pnpm build`        | Build the static files into `.output/public`.                                  |
| `pnpm serve:static` | Serve the last build on port 3000. See [Browser tests](#browser-tests).        |
| `pnpm check`        | Run the format, lint and type checks.                                          |
| `pnpm format`       | Format every file with Oxfmt. `pnpm format:check` only reports.                |
| `pnpm lint`         | Lint with Oxlint. Warnings fail.                                               |
| `pnpm typecheck`    | Check types with vue-tsc.                                                      |
| `pnpm generate:api` | Write the API types from the OpenAPI document. See [API client](#api-client).  |
| `pnpm test:e2e`     | Test the running application in Chromium. See [Browser tests](#browser-tests). |

## Settings

Set these in the environment or in a `.env` file here. The build stores their values in the static files, so set them before `pnpm build` and never put a secret in them.

| Variable                   | Default                 | Purpose                                |
| -------------------------- | ----------------------- | -------------------------------------- |
| `NUXT_PUBLIC_API_BASE_URL` | `http://localhost:8000` | Address of the API, no trailing slash. |

The application name is in `nuxt.config.ts`.

## API client

`$api` is one client for the whole application, created in `app/plugins/api.ts`. Paths, bodies and responses are typed from the API's OpenAPI document. Wrap each call in `unwrap` to get the response body:

```ts
const { $api } = useNuxtApp();
const profile = await unwrap($api.GET("/api/v1/auth/me"));
```

When the API refuses a request, `unwrap` throws an `ApiError` with `status`, `errorCode` and `details`. Branch on `errorCode`, never on the message. `UNEXPECTED_RESPONSE` means the answer did not come from the API, for example a proxy's error page. If no answer arrives, the error from `fetch` passes through. `useAsyncData` wraps errors, so read the `ApiError` from `error.value.cause`, as with `useProfile()`.

The client sends cookies, and the [session](#sessions) adds the access token.

### After the API contract changes

The types in `app/generated` are committed, and `pnpm build` never regenerates them. Do not edit them. After a contract change, run these in the project root, with the dependencies here installed:

```sh
make generate
make generate-check
```

`make generate` refreshes the OpenAPI document and then the types. Commit both. `make generate-check` changes nothing and names every type file that is out of date, with the command that fixes it. Then run `pnpm check` here, which reports the code that no longer matches the contract.

To refresh only the types from the current document, without Go, run `pnpm generate:api`.

## Sessions

`$session`, in `app/utils/session.ts`, is the only code that knows the access token. Pages use `isSignedIn`, `endedBy`, `signIn()` and `signOut()`.

- The access token lives in memory. A reload or a new tab gets a new one through the refresh cookie before the first page opens, so the user stays signed in.
- The refresh token arrives as an HttpOnly cookie. The copy in the response body is ignored. Never put either token in `localStorage`, `sessionStorage` or a readable cookie.
- A page is protected by `definePageMeta({ requiresSession: true })`. `app/plugins/route-guard.ts` sends signed-out visitors to `/login`, both when they open the page and when their session ends while they are on it, and returns them afterwards.
- When the access token expires, `$api` refreshes it and sends the request once more, in full. Requests in flight share one refresh.
- Signing out always ends the session in the browser. When the API does not confirm it, the sign-in page says that the session may still be active. A reload does not bring it back, and the user can sign in again.
- Only the API's refusal of the refresh cookie ends a session. When the API cannot be reached or answers with 429 or a server error, the page shows the problem and the user stays signed in.

This only controls what the browser shows. The API checks every request itself.

### Several tabs

The tabs of a browser share one refresh cookie. Each refresh replaces it, and the API closes the session when an old one is used again. `app/utils/sharedSession.ts` therefore coordinates the tabs:

- One tab at a time signs in, signs out or refreshes, under a [Web Lock](https://developer.mozilla.org/docs/Web/API/Web_Locks_API). Each tab gets an access token of its own, so no token travels between tabs.
- Local storage holds the key `session` with a made-up id for each sign-in and whether that session is open or how it ended. Every tab follows it. An answer that arrives after its session ended or was replaced is ignored.
- When another tab signs in while this one is signed in, this one reloads, so that nothing of the previous user stays on the screen.

Some situations still cost a session or some time:

- When the connection drops after the API replaced the cookie, the browser never receives the new one. The next refresh is refused and the user signs in again.
- When a tab is closed or reloaded while it refreshes, its request goes on. The next refresh waits up to 2 seconds for that answer. An answer that takes longer ends the session as above.
- A tab that cannot get its turn within 10 seconds reports that the server could not be reached. The user can try again.
- Browsers have Web Locks only on HTTPS and localhost. On any other address, two tabs that refresh in the same instant can end the session.

## Registration

`/register` creates an account and continues at `/login`. It starts no session. When another tab signed in meanwhile, that session stays and `/register` confirms the new account itself. The web application does not know whether the API requires a verified email address, so the same build works when `EMAIL_VERIFICATION_ENABLED` changes. The API decides at sign-in: when it answers `AUTH_EMAIL_NOT_VERIFIED`, the sign-in page explains what to do and offers a new link.

## Emailed links

The API emails links to `/verify-email?token=...` and `/reset-password?token=...`. The token is as good as a password until it is used or expires, so:

- `definePageMeta({ middleware: "emailed-token" })` moves it out of the address before the page loads. The page gets it once from `takeEmailedToken()` and keeps it in memory. Never store or log it.
- A reload therefore loses the token. The page then asks the user to open the email again, where the link still works until it is used.
- `nuxt.config.ts` sets a referrer policy that keeps the address of a page out of every request.
- The first request for the page does carry the token, so it can appear in the access log of the static host. `nginx.conf` keeps query strings and referrers out of the access log of the [production image](#production-image). A proxy in front of it has a log of its own.

`/verify-email` sends the token only when the visitor presses its button. Mail scanners open links too, and one that verified on load could use up the link or confirm an address that somebody else registered with.

`/forgot-password` and the form for a new verification link show the same answer for every address, because the API does not say whether an account exists. Keep it that way when you change the text.

Changing the password ends every session of the account, so `/reset-password` also ends the session in this browser and continues at `/login`. To confirm a finished step there, set `useSignInNotice()` before the navigation and add its text to `app/pages/login.vue`.

## Browser tests

`make test-feature` in the project root builds and starts everything these tests need, then runs them. To run only them, use `go test -count=1 -v ./tests/browser` there. Specs directly in `tests/` run with the default settings. Specs for other API settings go in a directory of their own, with a group in `../tests/browser/browser_test.go`.

To run them by hand instead:

The Playwright tests in `tests/` run against the static build and a real, seeded API. They start neither. These variables say where everything is, and the run stops at once when one is missing:

| Variable                                 | Value                                      |
| ---------------------------------------- | ------------------------------------------ |
| `E2E_WEB_URL`                            | Address of the static build.               |
| `E2E_API_URL`                            | Address of the API, as given to the build. |
| `E2E_MAILPIT_URL`                        | Address of Mailpit's web interface.        |
| `E2E_ADMIN_EMAIL` / `E2E_ADMIN_PASSWORD` | The seeded administrator, from `../.env`.  |

Use the same host name for both applications, such as `localhost`. The browser treats `localhost` and `127.0.0.1` as different sites and withholds the refresh cookie. The API needs the web address in `WEB_APP_URL` and `CORS_ORIGINS`, higher limits than usual, and its worker running, because the tests follow links from real emails. Set `AUTH_THROTTLE_LOGIN`, `AUTH_THROTTLE_REGISTER`, `AUTH_THROTTLE_MAIL` and `AUTH_THROTTLE_RESET` to, for example, `1000/1m`, and `THROTTLE_LIMIT` to `100000`.

The specs in `tests/short-access-token` wait for access tokens to expire, so they need an API with `ACCESS_TOKEN_TTL=3s`. The others pass with that setting too.

```sh
pnpm exec playwright install --only-shell chromium
NUXT_PUBLIC_API_BASE_URL="$E2E_API_URL" pnpm build
pnpm serve:static 3000 # keeps running; use another terminal for the next command
pnpm test:e2e 'tests/[^/]+\.spec\.ts$'
```

That runs the tests directly in `tests/`, which need `EMAIL_VERIFICATION_ENABLED=true`. To run those in a directory, restart the API with the settings of its group in `../tests/browser/browser_test.go` and name the directory, such as `pnpm test:e2e verification-off`.

Tests share the administrator and must not change it. `tests/support/accounts.ts` creates an account for one test, and `tests/support/mail.ts` finds the links it was sent.

`pnpm serve:static` takes the port as its argument or from `PORT`, listens on `HOST` (`localhost` by default) and fails when the port is taken.

## Components

The interface uses Tailwind CSS, shadcn-vue and Lucide icons. Copy in another shadcn-vue component with:

```sh
pnpm dlx shadcn-vue@2.9.0 add card
```

This can add dependencies. Commit `package.json` and `pnpm-lock.yaml` with the new component.

## Deployment

Deploy the web application and the API on the same site, for example `https://app.example.com` and `https://api.example.com`. The refresh cookie is `SameSite=Strict`, so the browser withholds it from an API on an unrelated domain. Build with `NUXT_PUBLIC_API_BASE_URL` set to the API's address, and set `WEB_APP_URL` and `CORS_ORIGINS` in the API to the exact origin of the web application. Requests from any other origin fail, and the pages then say that the server could not be reached.

### Production image

`Dockerfile` builds the application with the Node.js version in `.nvmrc` and the pinned pnpm, then packs the static files with nginx. The image needs no Node.js, runs as a non-root user and listens on port 8080. In the project root:

```sh
make web-image WEB_IMAGE=registry.example.com/web:1.0.0 NUXT_PUBLIC_API_BASE_URL=https://api.example.com
```

The address of the API is part of the static files, so setting it on the container has no effect: build an image for each address. The build ignores `.env` here. `nginx.conf` holds the rules that the next section describes, and lets browsers keep the files whose name changes with their content.

### Static host

Upload the contents of `.output/public` to any static host. Configure the host to answer every path that is not a file with `200.html` and status 200, without a redirect, so that links into the application open directly and keep their query string. For nginx:

```nginx
location / {
  try_files $uri /200.html;
}
```

A host that cannot do this but serves `404.html` for missing files, such as GitHub Pages, also loads the application, with status 404.
