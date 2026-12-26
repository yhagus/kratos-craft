# Generated project conventions

These conventions apply to every Go backend. The [project setup design](project-setup.md) records the decisions behind the web application and the testing options.

Fullstack projects keep the web application in `web/`, an independent package with its own dependencies, checks, static build and production image. The backend leaves that directory out of its Go packages (`ignore` in `go.mod`), Go checks, Protobuf module, Air and image. The root commands link them, with the Node.js and pnpm versions `web/` pins: `make generate` and `make generate-check` cover the types generated from the API, the feature suite runs the [browser tests](#browser-tests), and `make check` and `make ci` include the [checks and build](#pipelines) of `web/`.

The web application has pages to register, verify an email address, sign in and recover a password (`/register`, `/verify-email`, `/login`, `/forgot-password`, `/reset-password`) and a protected `/dashboard` with the user's own profile and sign-out. It keeps the access token in memory only and ignores the refresh token in the response body, since the API also sets it as an HttpOnly, `SameSite=Strict` cookie. Deploy both on the same site, as [ADR 0023](adr/0023-use-same-site-browser-sessions.md) requires.

Projects created with `--guide claude-code` carry a Project Guide: `AGENTS.md`, `CLAUDE.md` with the single line `@AGENTS.md`, `.claude/agents/go-implementer.md` and the skills in `.claude/skills/`. It names only paths, commands and conventions of that project, and needs nothing but Claude Code. A Fullstack project's `AGENTS.md` also covers the web application's conventions, commands and typed API client, while the agent stays out of `web/`.

## Runtime

- Target Kratos v3 with explicit constructor wiring and cleanup in `cmd/server`.
- Define typed configuration in `internal/conf/conf.proto`. Load non-sensitive defaults from `configs/config.yaml` and allow environment overrides. Support local `.env` files and ship a secret-free `.env.example`. Validate configuration before starting and report actionable errors without exposing secrets.
- Use `log/slog` with readable development logs, JSON production logs, configurable levels and sensitive field redaction. Log HTTP and gRPC requests with request IDs and trace IDs when available.
- Apply Protovalidate to requests. Keep business rules independent of transport and map errors centrally as described in [ADR 0010](adr/0010-share-validation-and-map-errors-at-transport-boundaries.md).

## Development

- Use Buf with `buf.yaml`, `buf.gen.yaml` and pinned plugins. Generate Go messages, Kratos HTTP bindings, OpenAPI documentation and gRPC bindings when selected. Commit generated source with its inputs.
- Provide `make generate`, `make proto`, `make proto-lint` and `make proto-breaking`.
- Run Air through `make dev` for local rebuilds and restarts. Keep Air out of production builds. In Fullstack projects with local development, `make dev` starts the API and the web application together, `make dev-api` and `make dev-web` start one of them, and stopping `make dev` stops both. When one exits, the other stops too. In Docker development they are independent services, so one keeps running when the other stops or fails.
- Ship one Dockerfile per application, `Dockerfile` and in Fullstack projects `web/Dockerfile`, whose last stage is the production image, and one Compose file, `compose.yaml`, for development. It starts the dependencies. With `--dev-env docker` each Dockerfile has a `dev` stage, and `compose.yaml` runs the applications from those. See [ADR 0024](adr/0024-one-dockerfile-per-application.md).
- Provide consistent Make targets for formatting with gofmt, import organization with goimports, linting with golangci-lint, static checks with go vet, vulnerability scanning with govulncheck, and Go tests with race detection and coverage.
- Provide `make test` for every Go test of the project, wherever it is, and `make test-feature` for the mandatory scenarios in `tests/` alone. Projects created with `--unit-tests` add `make test-unit` for isolated business rules tested beside the code. `make test` fails when an enabled suite has no tests, as `make test-feature` and `make test-unit` do for theirs. The pipelines run the same tests through `make cover`.
- Reject tautological tests through `make tests-check`, part of `make check`, so every pipeline and projects without one apply it. In Fullstack projects it also reads the browser specs, with a rule for the pinned Oxlint. The generated README explains the [review](test-review.md) it cannot replace.

### Browser tests

The feature package `tests/browser` of a Fullstack project runs the Playwright specs in `web/tests` in the pinned Chromium. It makes a fresh static build, serves it as a static host would, and runs the built server with its worker against the selected database, Redis and Mailpit, after migrating and seeding through the public commands. All ports are free ones, and everything it started ends with it, also after a failure or an interrupt.

It checks for Node.js, pnpm, the web dependencies and Chromium first. When one is missing it fails with the command that installs it, and never skips. Groups in `tests/browser/browser_test.go` run specs against an API with other settings, one after another at the address the build was made for. The sign-in specs also run with CSRF protection off. An empty group and a spec file outside every group both fail. Playwright's traces and the API log of a failed group stay in `web/test-results/<group>`.

### Pipelines

GitHub Actions and GitLab CI/CD run the parts of `make ci`, which projects without a pipeline run locally: `make check`, `make cover`, `make build` and `make image`. API only pipelines install Go alone.

In Fullstack projects `make check` ends with `make web-check`, the format, lint and type checks of `web/`, and `make ci` adds `make web-build`, the static build, and `make web-image`, the production image that serves it. The pipelines install the pinned Node.js, pnpm and locked dependencies for the check and test jobs, and Playwright's Chromium for the test job. They cache the pnpm store by lockfile. A failed test job keeps `web/test-results` as an artifact. On GitLab the containers of the tests run in the Docker-in-Docker service, while the API, the static files and Chromium run in the job itself and reach each other on `localhost`.

## Authentication and authorization

- Use established cryptographic libraries. Hash passwords with Argon2id. Require a securely generated JWT secret of at least 32 bytes and accept only HS256. Access tokens carry user and session IDs and default to 15 minutes.
- Accept bearer tokens in HTTP headers and gRPC authorization metadata. HTTP returns refresh tokens in JSON and a protected cookie and accepts either on refresh. Native gRPC uses the request and response messages. Both transports share sessions and revocation state.
- Generate random 256-bit refresh, verification and password reset tokens. Store SHA-256 digests for lookup. Rotate refresh tokens on every use and revoke the session on reuse. Default to a sliding 30-day refresh lifetime and a 90-day absolute session limit.
- Enable email verification and browser CSRF protection by default. The installer flags `--no-email-verification` and `--no-csrf` change runtime defaults without adding source variants. Browser CSRF checks do not apply to native gRPC.
- Apply [shared session checks](adr/0011-share-sessions-across-transports.md) and [method access policies](adr/0012-declare-access-on-protobuf-methods.md). Combine grants across all current roles. Report unhealthy dependencies at `/health`.
- Log authentication successes and failures, refresh-token reuse, session revocations, password changes and resets, role and permission changes, and administrative actions as structured events. Exclude credentials and raw tokens.
- Defer OAuth, social login, MFA, API keys and a separate audit database beyond the first release.

## Background work and mail

- Use the [transactional outbox](adr/0013-record-mail-in-a-transactional-outbox.md) and [combined or separate processes](adr/0014-run-api-and-workers-from-one-binary.md). Run jobs through Redis and Asynq.
- Allow five total delivery attempts with exponential backoff starting at ten seconds. Remove completed jobs immediately and retain sanitized failure metadata for seven days. Skip expired verification and reset links.
- Embed HTML and plain-text templates under `internal/mail/templates` for verification, password reset and password change notifications. Use SMTP with Mailpit locally.
- Provide a small Redis cache interface for get, set, delete and expiry. Business queries require explicit caching and invalidation decisions.

## Operations

- Run migrations explicitly before deployment. Server startup never applies migrations. Local setup uses `make db-migrate`, `make db-seed`, then `make dev`.
- Create migrations with `make db-create NAME=add_phone_to_users`, without a database connection. PostgreSQL and MySQL projects get a Goose SQL file. MongoDB projects get a Go file with an up and a down function, listed in `migrations/registry.go`. [Unfinished migrations](#unfinished-migrations) never run.
- Keep `/health` compatible with the Nest contract by checking the database and Redis. Expose `/livez` for process liveness and `/readyz` for traffic readiness. Serve Swagger UI at `/docs` and the specification at `/openapi.json`. Allow disabling documentation in production.
- Make OpenTelemetry trace export over OTLP and restricted Prometheus `/metrics` exposure configurable. Starting the application requires no telemetry backend. Shut down HTTP, gRPC, workers and database clients gracefully.
- Default Docker Compose services are the selected database, Redis and Mailpit. The optional `observability` profile adds Prometheus, Grafana, OpenTelemetry Collector and Jaeger. Include a dashboard for request rates, latency, errors and background jobs.

### Unfinished migrations

A new migration has placeholders in place of its up and down operations. The migration commands refuse to run an operation that is not written yet, instead of recording a change that never happened.

- `make db-migrate` checks every pending migration before it applies the first. One unfinished up operation stops them all, including finished migrations with lower numbers, so the history never stops partway.
- A migration with a finished up and an unfinished down operation applies. `make db-rollback` then refuses it and leaves it applied.
- In SQL projects, a section that is missing or holds no SQL is unfinished as well. `SELECT 1;` states that there is nothing to do or undo.
- In MongoDB projects, a function that still uses its placeholder is unfinished, whatever else it does, and so is a migration listed without that function. `return nil` states that there is nothing to do or undo.

Creation never overwrites a file and leaves the migrations as they were when it fails. It refuses a name that another migration already uses and a second creation that runs at the same time. In MongoDB projects it also refuses:

- a registry that is not one plain list in order, does not parse or cannot be written
- a name whose file Go would skip because it ends like a test or platform file, such as `add_linux`

## Environments

| Mode | Behavior |
| --- | --- |
| Development | Local configuration, readable logs, documentation and hot reload |
| Test | Isolated infrastructure and deterministic test settings |
| Production | Strict startup checks, secure cookies, structured logs and restricted operational endpoints |

Production rejects missing secrets, known placeholders and insecure development defaults. Keep the outbox encryption key independent of the JWT secret. Preserve the key across restarts so pending mail remains readable.

## Generated artifacts

Run `make generate-check` in generated-project CI and the kit verification pipelines. Regenerate Protobuf bindings, OpenAPI specifications and applicable sqlc output with pinned tools and fail on differences, including added or missing files. Ordinary builds use committed artifacts.

Fullstack projects also regenerate the web client's TypeScript types from the OpenAPI specification, as described in [ADR 0022](adr/0022-derive-web-types-from-the-http-contract.md). The check never installs a tool or dependency. It names the missing one and the command that provides it, and the generated pipelines install the pinned versions first.

The OpenAPI specification describes the responses in the [HTTP contract](contract.md), which the adapter shapes outside Protobuf. `configs/openapi.yaml` and `scripts/openapi.yq` hold those corrections as generation inputs. The contract scenario in `tests/migration/contract_test.go` compares live responses and the published specification with hand-written expectations.
