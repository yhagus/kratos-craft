# Project setup

**Implemented.** This design records what was agreed for the project type, unit tests, Project Guide, web application and migration command, in the words of the time it was approved. The [installer reference](installer.md) describes the resulting options.

The default creates a standalone Go API with feature tests. A developer can independently add the web application, unit tests or Project Guide. The same installer release must produce the same source and dependency inputs for the same choices, while generating fresh local secrets.

## Wizard

**Recommended settings** asks for the project directory, Go module, project type, database and Project Guide. Use GORM for PostgreSQL and MySQL and the official driver for MongoDB unless a compatible database access option was supplied. Keep the existing defaults and CI provider inference for the remaining choices. **Customize everything** exposes the full set of choices, including optional unit tests.

Both paths honor explicit flags and [presets](installer.md#input), skip answered questions and show the resolved choices for confirmation before writing. The existing `--yes` path uses defaults for unanswered questions without prompting.

Both wizard paths ask this question unless a flag or preset already supplies the project type.

```text
What would you like to build?

❯ API only
  Fullstack
```

**API only** is selected by default and skips frontend setup entirely. **Fullstack** adds Nuxt in `./web`. The project type controls whether the frontend exists. The separate `--no-install` flag only skips dependency installation.

| Choice | Default | Alternative | Flag | Preset key |
| --- | --- | --- | --- | --- |
| Project type | API only | Fullstack | `--type api` or `--type fullstack` | `type` |
| Tests | Feature tests | Feature tests plus unit tests | `--unit-tests` | `unit-tests` |
| Project Guide | None | Claude Code | `--guide none` or `--guide claude-code` | `guide` |

These two inputs must produce the same choices for the billing project. The first supplies flags directly.

```sh
kratos-craft billing --type fullstack --db postgres --orm sqlc --unit-tests --guide claude-code --yes
```

The second uses `kratos-craft billing --config team.yaml --yes` with this preset.

```yaml
type: fullstack
db: postgres
orm: sqlc
unit-tests: true
guide: claude-code
```

## Installation and recovery

Apply the existing [staging and merge policy](adr/0016-stage-generation-before-updating-the-target.md) to every selected file, including `web/`, `AGENTS.md`, `CLAUDE.md` and `.claude/`. A dry run lists the selected files and setup steps without writing or downloading anything. Preserve existing environment files and require confirmation before overwriting other files.

Publish complete source before installing dependencies. If a local prerequisite is missing or a download fails, preserve that source, report which step failed and print the recovery command and working directory. Developers should be able to resume without rerunning the installer.

| Selection | Dependency setup |
| --- | --- |
| API only | Use the existing Go workflow. Skip all JavaScript tooling. |
| Fullstack, local development | Set up Go dependencies at the root and install web dependencies from the pinned lockfile in `web/`. Report the required Node.js and pnpm versions when either is missing. |
| Fullstack, Docker development | Run web setup inside the container. Starting development requires neither Go, Node.js nor pnpm on the host. |
| Any project with `--no-install` | Skip all installer dependency setup and print the relevant next steps. Include all selected files and lockfiles. |

## Web application

Both project types provide the same [HTTP contract](contract.md). [ADR 0019](adr/0019-optional-independent-web-application.md) keeps the Go backend independent of the web build.

Fullstack adds a client-rendered Nuxt and TypeScript application in `./web`. Use Tailwind CSS, shadcn-vue and Lucide for the interface, Oxfmt for formatting and Oxlint for linting. All pages use a shared typed API client. The application builds to static files for independent deployment.

| Route | Behavior |
| --- | --- |
| `/login` | Sign in with email and password. |
| `/register` | Create an account and direct the user to sign in. Handle verification when the API requires it. Registration itself never starts a session. |
| `/verify-email` | Accept the token in a verification email and verify the account. |
| `/forgot-password` | Request a password reset email. Show the same response whether or not the account exists. |
| `/reset-password` | Accept the token in a reset email and a new password. |
| `/dashboard` | Show the signed-in user's profile and provide logout. |

Leave user administration, role management and business features to the developer.

### Client and HTTP contract

Correct the OpenAPI generation inputs and regenerate the committed document. Keep the runtime behavior and [HTTP contract](contract.md) intact. For example, registration returns `201` with the user, resending verification and requesting a reset return an empty `202`, and verification, password reset and logout return an empty `204`. Describe the actual error envelope, array shapes and cookie behavior as well.

Generate and commit TypeScript types in `web/` from that document. The shared client consumes these types. Use pinned tools in the fullstack regeneration check and fail CI on changed, missing or added artifacts. Verify HTTP responses independently of the generated document so both artifacts cannot agree on the same mistake. See [ADR 0022](adr/0022-derive-web-types-from-the-http-contract.md).

### Browser sessions

- Keep the access token in memory. Use the API's HttpOnly refresh cookie for session restoration after reload. Ignore the refresh token in the JSON response and keep credentials out of local and session storage.
- Coordinate refresh across in-flight requests and tabs. Reusing a rotated token revokes the session. After logout or confirmed revocation, clear signed-in state in every tab and prevent a late refresh from restoring it.
- Handle `AUTH_EMAIL_NOT_VERIFIED` with verification and resend instructions. When verification is disabled, allow immediate sign-in after registration. Respect the running API's behavior even if its settings change after generation.
- Use credentialed requests and the configured trusted origin. Deploy the web application and API on the same site, for example `https://app.example.com` and `https://api.example.com`, to preserve the existing cookie policy. Set `WEB_APP_URL` and `CORS_ORIGINS` to the web origin. Ensure direct links to both email routes load the application with their token intact.

See [ADR 0023](adr/0023-use-same-site-browser-sessions.md) for the deployment constraint and refresh policy.

### Versions

At each kratos-craft release, select the latest Active LTS patch of Node.js and compatible stable releases of pnpm, the web tools and dependencies. Pin exact versions and ship the pnpm lockfile with the installer. Two runs of the same release should produce identical dependency inputs even months apart. Developers decide when to update an existing project.

### Development

Support the same commands from the project root in local and Docker development. The web origin matches the existing defaults for `WEB_APP_URL` and `CORS_ORIGINS`.

| Command | Fullstack |
| --- | --- |
| `make dev` | Start both applications. |
| `make dev-api` | Start the backend on port 8000. |
| `make dev-web` | Start the web application on port 3000. |

API-only projects retain their existing `make dev` workflow and require no JavaScript tooling. Starting either application never runs migrations or seeds.

Local `make dev` stops both applications when one exits. In Docker they are independent services, so one keeps running when the other stops or fails.

## Tests

The installer and every generated project require feature tests. Unit tests are off by default and can only supplement the feature suite. Apply [ADR 0020](adr/0020-keep-feature-tests-mandatory.md) to both kinds of tests.

| Command | Scope |
| --- | --- |
| `make test` | All enabled tests, including the mandatory feature suite. |
| `make test-feature` | Feature tests through public entry points. Fullstack includes browser tests against the real API. |
| `make test-unit` | Supplementary unit tests when enabled. Place Go examples beside the business rules they exercise. |

Reject tautological tests. CI must flag mechanically detectable violations such as comparing an expression to itself. Reviewers and coding agents must also identify the behavior that could regress and verify that the expected outcome is independent. For example, after a developer rolls back one migration, the status command must report that migration as pending. Computing the expected status with the same code that produces the command's output would hide a defect in that code.

### Feature test boundaries

Drive the compiled installer, shell installer, wizard, generated commands, HTTP and gRPC endpoints or the browser. Helpers may provision infrastructure, prepare database fixtures and inspect observable persisted outcomes. Never exercise a feature by calling business handlers, repositories or private functions directly, or by mocking internal repositories.

Audit the installer and generated suites, including the direct cache and role transaction calls in the generated migration suite. Preserve observable regression coverage through real entry points. Put isolated business-rule examples beside the code only when unit tests are selected. Keep test-only entry points out of production code.

### Browser feature tests

Pin Playwright and run Chromium against a real generated API, the selected database, Redis and Mailpit. Run the suite through `make test-feature` and the selected generated CI pipeline. Cover these outcomes.

1. Register, follow the verification email in Mailpit, sign in and see the correct profile. Also verify sign-in with email verification disabled.
2. Reload the dashboard and restore the session. Trigger concurrent refresh demand from two tabs and verify both remain signed in.
3. Log out in one tab and verify the other loses access. Confirm that a revoked session cannot be restored.
4. Request a password reset, follow the emailed link, set a new password and verify that only the new password works.

### Installer verification

Keep the 240 backend renders and 40 backend runtime suites. Verify project type, unit tests and Project Guide independently and in representative combinations, including a project with all three options enabled. Before release, complete a browser journey against the generated API as required by [ADR 0021](adr/0021-test-optional-project-choices-separately.md).

## Project Guide

Claude Code is the only supported assistant. Put all shared project instructions in the generated root `AGENTS.md`. Tailor them to the chosen database, database access option, layout, pattern, transports and tests. Include frontend conventions only for Fullstack. Leave `web/` outside the Go agent's editing scope.

The entire generated `CLAUDE.md` is one line.

```text
@AGENTS.md
```

| File | Purpose |
| --- | --- |
| `AGENTS.md` | Describe the project's structure, commands and conventions in fewer than 100 lines. |
| `CLAUDE.md` | Import the sibling `AGENTS.md` with no other text. |
| `.claude/agents/go-implementer.md` | Provide a portable Go implementer that works without personal hooks or global skills. |
| `.claude/skills/add-feature/SKILL.md` | Trace a feature through the selected layout and pattern. |
| `.claude/skills/database-migration/SKILL.md` | Create, inspect, apply and roll back a migration for the chosen database. |
| `.claude/skills/feature-testing/SKILL.md` | Test a public behavior with an independent expectation. |
| `.claude/skills/regenerate-code/SKILL.md` | Rebuild generated artifacts from the inputs used by this project. |

Bundle a self-contained adaptation of the Go implementer with the installer. Target fewer than 150 lines for the agent and fewer than 60 lines per skill. Load skills on demand. Point to the actual project files and commands instead of copying framework documentation.

With Claude Code already installed, the guide must work on a fresh machine without additional global installations, personal hooks, external MCP dependencies or running services. Never read the developer's home directory to assemble the guide. Choosing None adds no Project Guide files and leaves existing guidance alone.

## Migrations

Keep the [existing migration model](adr/0006-version-database-changes-independently-of-data-access.md). PostgreSQL and MySQL use versioned Goose SQL files. MongoDB uses versioned Go migrations. Developers explicitly run `make db-status`, `make db-migrate` and `make db-rollback` through the Go migration command. Seeding remains a separate `make db-seed` step. Server startup never applies migrations.

Add a creation command to generated projects. Either form below should prepare the same migration for editing without applying it.

```sh
go run ./cmd/migrate create add_phone_to_users
make db-create NAME=add_phone_to_users
```

Creation works without a database connection. Allocate the next sequence number from the project's migrations, reject collisions and provide both up and down templates. For a project whose last migration is `00007_audit_events`, the example above produces the following changes.

| Database | Result |
| --- | --- |
| PostgreSQL or MySQL | Write `migrations/00008_add_phone_to_users.sql` with Goose up and down sections. For sqlc projects, remind the developer to regenerate bindings after editing the SQL. |
| MongoDB | Write `migrations/00008_add_phone_to_users.go` with up and down functions and register the migration in sequence. |

### Migration safety

- Never overwrite a migration. If creation fails, leave the migration set and MongoDB registry as they were before the command.
- An untouched template must fail with a clear message when run. Leave the migration pending and preserve the previous history. A placeholder rollback must also fail instead of recording a reversal it did not perform.
- Check every pending migration before applying the first. One unfinished migration stops them all, including finished ones numbered before it, so the history never stops partway at a forgotten template. Treat a section without SQL as unfinished. A migration with a finished Up and an unfinished Down applies and then refuses to roll back.
- For MongoDB, a function that still uses its placeholder is unfinished, whatever else it does. Refuse to create a migration when the registry is not a plain list in order, cannot be written or does not parse, and when Go would skip the file because its name ends like a test or platform file.
- Reject a name another migration already uses, and a second creation that runs at the same time.
- Verify the workflow through the public commands. Create offline, confirm pending status, try the untouched template, implement the change, apply it twice, inspect the result and roll back. Confirm the second application is a no-op and rollback returns the migration to pending.
