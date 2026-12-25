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

| Command             | Purpose                                                                       |
| ------------------- | ----------------------------------------------------------------------------- |
| `pnpm dev`          | Start the development server on port 3000.                                    |
| `pnpm build`        | Build the static files into `.output/public`.                                 |
| `pnpm preview`      | Serve the last build on port 3000.                                            |
| `pnpm check`        | Run the format, lint and type checks.                                         |
| `pnpm format`       | Format every file with Oxfmt. `pnpm format:check` only reports.               |
| `pnpm lint`         | Lint with Oxlint. Warnings fail.                                              |
| `pnpm typecheck`    | Check types with vue-tsc.                                                     |
| `pnpm generate:api` | Write the API types from the OpenAPI document. See [API client](#api-client). |
| `pnpm test:api`     | Test the API client against the running, seeded API.                          |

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

The client sends cookies but no access token. Add one with [middleware](https://openapi-ts.dev/openapi-fetch/middleware-auth): `$api.use({ onRequest({ request }) { ... } })`.

### After the API contract changes

The types in `app/generated` are committed, and `pnpm build` never regenerates them. Do not edit them. After a contract change, run these in the project root, with the dependencies here installed:

```sh
make generate
make generate-check
```

`make generate` refreshes the OpenAPI document and then the types. Commit both. `make generate-check` changes nothing and names every type file that is out of date, with the command that fixes it. Then run `pnpm check` here, which reports the code that no longer matches the contract.

To refresh only the types from the current document, without Go, run `pnpm generate:api`.

### Testing the client

With the API running and seeded, `pnpm test:api` signs in as the administrator from `../.env`. Set `NUXT_PUBLIC_API_BASE_URL` when the API is not on http://localhost:8000.

## Components

The interface uses Tailwind CSS, shadcn-vue and Lucide icons. Copy in another shadcn-vue component with:

```sh
pnpm dlx shadcn-vue@2.9.0 add card
```

This can add dependencies. Commit `package.json` and `pnpm-lock.yaml` with the new component.

## Deployment

Upload the contents of `.output/public` to any static host. Configure the host to answer every path that is not a file with `200.html` and status 200, without a redirect, so that links into the application open directly and keep their query string. For nginx:

```nginx
location / {
  try_files $uri /200.html;
}
```

A host that cannot do this but serves `404.html` for missing files, such as GitHub Pages, also loads the application, with status 404.
