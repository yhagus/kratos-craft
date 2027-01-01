# Embedded layers

Keep shared Standard, layer-first Go files under `_base` with imports rooted at
`example.com/starter`. To update common dependencies, copy the generated
project's tidy go.mod back to `_base/go.mod.tmpl` with that module name and
keep its checksums in `_base/go.sum`. Every project uses this checksum set.
Include sums for optional requirements there too.

Selected directories under `_type`, `_transport`, `_db`, `_orm`, `_persistence`,
`_pattern`, `_layout`, `_dev`, `_ci` and `_guide` add files relative to their root, and
so does `_unit` with `--unit-tests`. For example,
`_transport/both/internal/server/grpc.go` contributes `internal/server/grpc.go`.
Each destination must have one owner. Put alternatives in mutually exclusive
layers. Keep incomplete options disabled in options.Settings.Validate.

A layer may also supply a manifest.yaml. A layout layer relocates shared
packages with rules, never lists of individual files, as `_layout/feature`
does:

```yaml
relocate:
  internal/biz:
    dir: internal/platform
    split:
      - {files: [user.go, user_*.go], dir: internal/user, rename: {UserRepo: Repository}}
  internal/data: {dir: internal/platform/data}
```

A rule moves every file of that package, from any selected layer, and the
packages nested in it (`internal/data/sqlcdb` goes to
`internal/platform/data/sqlcdb`, keeping its name). `package` renames the moved
package itself and defaults to the base name of `dir`. `rename` renames its
package-level identifiers, at their declarations and at every qualified use.
`split` divides the package by file name: a file matching an entry's `files`
patterns (`path.Match`) moves to that entry's package, with its own `dir`,
`package` and `rename`, and every other file follows the rule. A test file
follows the file it tests: `auth_test.go` goes where `auth.go` does. Rendering
rewrites import paths and qualifiers by where each identifier went
(`biz.UserRepo` becomes `user.Repository`, `biz.Auditor` becomes
`platform.Auditor`), qualifies and imports references between the parts of a
split package, and gives an importer of the original package one import per
part it uses. Parts that share a package name, such as the `service`
subpackages, are imported as `userservice`, `roleservice` and so on. Where a
file or its package already declares a part's name, as a `user` data model
does, the import takes the name followed by the original one (`userbiz`).
Rendering fails when a split would separate a method from its type or leave
a reference to an unexported identifier in another part; keep such files
together or export the identifier. Comments, documentation and configuration
follow too: whole-path mentions of a relocated directory move
(`internal/data/queries` in `sqlc.yaml`) and qualified identifiers take the
new qualifier and name. Write shared files so these rules suffice: refer to
relocated directories by their whole relative path, or through a variable as
`scripts/check-sqlc.sh` does, keep the original package name equal to its
directory name, and give each file one feature, named for it.

Other manifest keys contribute to shared files. For example

```yaml
require: {example.org/driver: v1.2.3}
environment: {DB: postgres}
services:
  db: {image: postgres:16-alpine}
targets: {db-status: go run ./cmd/migrate status}
sections: {database: Run make db-status to check migration status.}
```

Requirements merge into go.mod. Configuration and documentation files with
a `.tmpl` suffix use Go text/template with the project fields plus
`.Environment`, `.Services`, `.Targets` and `.Sections`. The installer strips
the suffix. Use one template per shared file, for example `_base/.env.example.tmpl`

```
{{range $key, $value := .Environment}}{{$key}}={{$value}}
{{end}}
```

`container` lists the addresses the application uses when it runs as a
Compose service, keyed like `environment`, for example
`container: {DB_ADDR: "postgres:5432"}`. Each layer that adds a Compose
service adds its address there.

`isolated` lists top-level directories that hold a package of their own in
another language, as `_type/fullstack` does with `isolated: [web]`. Their
files are copied byte for byte, without relocation, except that a file with
the `.tmpl` suffix is rendered as elsewhere. Keep that for files that depend on
a choice, such as `web/Dockerfile.tmpl`. The directory also becomes an `ignore` line in go.mod, and
templates read `.Isolated` to keep other backend tools out of it (the
Makefile's `GO_FILES`, `buf.yaml`, `.air.toml` and `.dockerignore`). A new
tool that walks the project needs the same exclusion, since an installed
`node_modules` can hold Go and Protobuf files.

Conflicting contributions fail before publication. Keep manifests secret-free.

## Layouts

`_layout/layer` keeps the shared sources as written, with Kratos names such
as `biz.UserRepo` and `biz.UserUsecase`. Every business port is named
`<Name>Repo` and every use case `<Name>Usecase` (`biz.RoleRepo`,
`biz.AuthUsecase`), and `data.Store` implements every port. `_layout/feature`
splits `internal/biz` and `internal/service` by file name into the
`internal/user` (`user.go`, `user_*.go`), `internal/role` (`role.go`,
`role_*.go`, `permission.go`) and `internal/auth` (`auth.go`, `account.go`,
`seed.go`, `token.go`, `session.go`, `profile.go`) features, each with a
`service` subpackage, and sends every other file to `internal/platform` and
`internal/platform/service`. A feature's own types drop its name
(`user.Repository`, `role.Usecase`, `auth.Usecase`). `internal/data` moves
whole to `internal/platform/data`: `data.Store` implements every feature's
repository, and its methods share transactions, models and helpers that Go
keeps in one package. Features depend on `platform`, `auth` on `user` and
`role`, and `user` on `role`, never the reverse; `user` ends sessions through
its `SessionDenier` port rather than importing `auth`. A type rename in the
shared sources needs the matching rename rule in `_layout/feature`. Each
layout adds its README section. A new file joins the feature its name
matches, or `platform`; a file for a new feature needs a `split` entry, and a
new package a rule.

## Patterns

`_pattern/standard` and `_pattern/cqrs` each supply the user and role
operations: in the business package `user_usecase.go` and `role_usecase.go`
(Standard) or `*_command.go` and `*_query.go` handlers (CQRS),
`internal/service/user.go` and `role.go` (`UserService`, `RoleService`),
`internal/service/profile.go` (`AuthService.UpdateProfile`), `cmd/server/services.go` (`newUserServices`)
and the README section. Neither supplies tests: the shared suite reaches
both through the running server.
Both build on the shared `_base/internal/biz/user.go` and `role.go`, which
keep the repository and transaction contracts and the write steps
(`newUser`, `insertRole`, `updateRole`, `deleteRole`) so persistence
behaves the same. Query handlers take the read-only `UserReader` and
`RoleReader` subsets. A feature-first rename for a pattern identifier goes
in `_layout/feature`; it must not collide with a package-level name or a
local in the package it joins.

## Web application

API only adds no layer. `_type/fullstack` supplies the web package, its
README section, the feature package `tests/browser`, the tautology rule for
its specs and `scripts/web-types.sh`, the last step of `make generate` and
`make generate-check`. `make web-check` and `make web-build` run the package's
own checks and build, and `make web-image` builds its `Dockerfile`. Everything
that needs the tools of `web/` calls `scripts/web-tools.sh` first, the one
place that checks them and says how to install them. `.Fullstack` tells
templates that the layer is there. Both types
must ship the same backend: list any other difference, with its reason, in
`TestProjectTypesShareTheBackend`.

Everything under `templates/` is embedded, ignored files included, so work on
the web package in a generated project (`make playground TYPE=fullstack`) and
copy the sources back. `TestEmbeddedFilesAreSources` fails when dependencies,
build output or a `.env` stay behind here. To update the pins, set exact
versions in `package.json` (and `.nvmrc` with `engines.node`), run
`pnpm install`, `pnpm check` and `pnpm build` there, then copy back
`package.json` and `pnpm-lock.yaml`. A new pnpm version also goes into the
setup section of `web/README.md`, which names it twice, and a new Node.js
version into its `Dockerfile.tmpl`. `TestDevelopmentModes`
fails when either file names another version than `web/` pins.

## Transports

`_transport/both` and `_transport/http` each supply `internal/server/transports.go`
(`NewTransports`), `internal/conf/transport.go` (listen addresses) and
`tests/migration/transport_test.go` (`rpcEnabled`). Only `both` ships
`internal/server/grpc.go` and its request observer `observe_grpc.go`; both keep the Protobuf, HTTP and gRPC bindings. To
add a service, add a field to `server.Services`, construct it in
`cmd/server/main.go`, register it in `NewHTTPServer` and `NewGRPCServer`, and
gate gRPC-only test steps on `rpcEnabled`.

## API description

`make proto` writes `_base/internal/server/openapi.swagger.json` (OpenAPI 2) in
two steps: protoc-gen-openapiv2 reads the Protobuf files and
`_base/configs/openapi.yaml`, then `_base/scripts/openapi.yq` applies the rules
of `internal/server` that the generator cannot express. Change those inputs,
run `make generate` in a generated Fullstack project with its web dependencies
installed, then copy back the file and the types made from it,
`_type/fullstack/web/app/generated/api.ts`. `TestGeneratedWebTypes` fails when
the two disagree. Run it with `make test-web`, which fails without the Node.js
and pnpm versions `web/` pins, where `go test` skips it.
A change to
`encodeResponse`, `decodeBody` or the error envelope needs the matching change
in `openapi.yq`; a new operation, field or error code needs its entry in the
inputs and in `_base/tests/migration/contract_test.go`.

## Pipelines and developer commands

`_base/Makefile.tmpl` pins goimports, golangci-lint and govulncheck and
defines the checks every project shares; `make check` and `make ci` group
them. `_ci/github` and `_ci/gitlab` ship a pipeline that only runs those
Make targets, after installing the pinned web tools, Chromium included, in a
Fullstack project, plus the README `ci` section, which has to be true for both
project types; `_ci/none` ships the section
alone. Keep checks in the Makefile so `make ci` reproduces any pipeline,
and keep the pipelines' Go version (`1.26.x`, `golang:1.26`) on the minor
version of `_base/go.mod.tmpl`. Templates pass `make lint` (`_base/.golangci.yml`)
and `make imports-check`, which keeps the project's own imports in a
last group: write `example.com/starter` imports after third-party ones.
`TestPipelinesRunMakeCI` checks that either pipeline runs exactly the parts of
`make ci`, so add a step to both and to `ci`.

`make tests-check` runs `_base/scripts/check-tests.go`, which rejects
tautological assertions using only the standard library. This repository's
`make tests-check` runs the same file over its own tests and every layer. Add
a rule there with a line in
`tests/installer/testdata/integrity/tautologies.go.txt`, and a legitimate
look-alike in `independent.go.txt`. Report only what the source alone proves:
a false positive costs more than a miss.

In a Fullstack project the target then runs the pinned Oxlint over `web/tests`
with `_type/fullstack/scripts/web-tests.oxlintrc.json`, whose rule lives in
`web-tests-plugin.mjs` beside it. Its fixtures are `tautologies.ts.txt` and
`independent.ts.txt`. `TestWebPackageBuilds` runs them, also through
`make test-web`.

## Test suites

Feature suites live in `tests/` and are mandatory. `_unit` holds the
supplementary unit tests, each named after the file it tests and in the same
package, `internal/biz/role_test.go` for `role.go`. They must pass with every
pattern, layout and database, so test only shared `_base` code, and take
expected values from the rule rather than the code. No other layer may add a
`_test.go` outside `tests/`: `TestRenderMatrix` rejects it.

`_base/Makefile.tmpl` lists the enabled suites in `SUITES`.
`_base/scripts/test-packages.sh` selects Go packages by location. Its Go helper
checks the active test files for a test, fuzz target or runnable example.
Helper files alone fail `test-feature` and `test-unit`, which also stops
`test`, `test-race` and `cover`. Those three run `./...`, so start a suite in
another language from a Go package in `tests/`, as the browser tests do. Then
every command includes it.

`_type/fullstack/tests/browser` runs the Playwright specs of `web/tests`. It
starts the database through `tests/support` and works for every `_db`
layer unchanged. Its `groups` pair specs with API settings: add one for specs
that need other settings. `make test-browser` runs it in a generated project
and fails without the pinned Node.js and pnpm.

## Development environments

`_dev/<environment>` holds what both project types share in one development
environment, and `_dev/<environment>-<type>` what one type adds:
`_dev/local-api` runs Air as `make dev`, while `_dev/local-fullstack` runs it
as `make dev-api` beside `make dev-web`, and starts both from `make dev`
through `scripts/dev.sh`. Keep Air on one version in both manifests and in
`_base/Dockerfile.tmpl`.

Docker development adds to files that every project has.
`_base/Dockerfile.tmpl` and `_type/fullstack/web/Dockerfile.tmpl` get a stage
named `dev`, which no production stage may use. `_base/compose.yaml.tmpl`
writes the services of the manifests, preceded by `app`, which runs Air with
the `container` addresses, and in a Fullstack project by `web`.

`_dev/docker-fullstack` ships the start script of `web` with the three targets.
The script installs from the lockfile into a volume that covers
`web/node_modules`, and runs every command as the owner of the checkout. It
refuses to start when the image has other versions than `web/` pins. pnpm's
comes from `web/package.json`, but the Dockerfile repeats the Node.js version,
so change it with `web/.nvmrc`.
`TestContainerFullstack` covers this environment.

`project.Steps` in `internal/project/setup.go` lists the dependency steps the
installer runs, shows in a dry run and reports when they fail. Docker
development has none. It reads the
Node.js and pnpm versions from the published `web/package.json`. Keep
`README.md.tmpl` and `quickStart` in `internal/cli/root.go` in step for every
mode.

A `Dockerfile` without a target builds the production image, so its stage stays
last. The one in the root builds all of `cmd/` and copies `configs/` and
`migrations/` when present, without Air. The one in `web/` serves the static
build with nginx: `web/nginx.conf` follows the same rules as
`web/scripts/serve-static.ts`, so change both. `TestWebImage` checks it. Pin the
latest stable patch release of the official nginx image.
When a persistence pairing becomes selectable, add it to `persistence` in
`tests/installer/image_test.go` to smoke-test its image and container
development.

## Project Guide

`_guide/claude-code` supplies the guide of `--guide claude-code` and its README
section; the default, None, adds no layer. Its templates render from the
project fields, so describe a choice only inside the condition that selects it.
Relocation rewrites whole directories and qualified names (`internal/data`,
`biz.RoleUsecase`) but cannot tell which feature a file joins: choose between
`internal/biz/role.go` and `internal/role/role.go` with `.Layout`. Write every
command, path and name as code. `TestProjectGuide` checks that each one,
including the `pnpm` scripts of `web/`, exists in contrasting projects, that no
other choice is mentioned, and the line limits. `TestRenderMatrix` checks that
the Go types a generated README names exist, so a layer's README section may
name only types that every pattern and layout it renders with has. The guide's
web conventions are in the `.Fullstack` block at the end of `AGENTS.md.tmpl`,
and the web suites have their row in the `feature-testing` table. Keep the text
self-contained: it may not rely on personal configuration, hooks, MCP servers
or the installer.

## Persistence

`_db/<db>` owns what every access option shares for one database: `Open` in
`internal/data`, migrations, Compose service and settings. `_sql` joins
every relational selection (`options.Settings.Relational`) with what
PostgreSQL and MySQL share: `cmd/migrate`, which takes its Goose dialect
from `_db/<db>/cmd/migrate/dialect.go`, its Make targets,
`tests/schema/lifecycle_test.go`, the migration lifecycle scenario, and
`tests/support/state.go`, the fixtures whose SQL both accept. MongoDB
has its own `cmd/migrate`, targets and scenario, and `_base/tests/schema`
holds the helpers both scenarios use. `_orm/<orm>` owns the stores and keeps
their SQL portable across databases. `_persistence/<db>-<orm>` holds what
one pairing alone needs, such as GORM's dialect in
`internal/data/dialect.go`. List a pairing in `options.PairingChoices` (with
a wizard label) once its suite passes, and a new database in
`options.DatabaseChoices`. The first pairing listed for a database is its
default access option when `--db` is selected alone.

`_base/internal/migration` numbers new migrations for every database. Its
`Create` validates the name, holds a lock file in `migrations/`, rejects
duplicate numbers and used names, and passes the new ID to a callback that
writes the files. The callback must undo its own work when it fails;
`migration.WriteFile` never overwrites a file and removes a partial one.
`_sql/cmd/migrate/finished.go` keeps Goose from opening a migration whose
section for the requested direction holds no SQL or still has the
placeholder. The placeholder must parse in every sqlc engine and fail in
every database.

A new MongoDB migration also joins the list in `migrations/registry.go`.
`_db/mongodb/cmd/migrate/registry.go` parses that file, inserts one entry
before the closing brace and replaces the file by renaming, after the
migration itself is written, so the package compiles at every step. It
refuses a list it cannot read (anything but `var all = []Migration{...}` with
literal names in order), and creation refuses names Go would skip as test or
platform files. `migrations/unfinished.go` embeds the package's sources and
looks for the placeholder variables in a migration's file, which covers each
function without running it and works in the compiled production command.
Keep the placeholder names there and in `create.go`'s template in step.

MongoDB pairs only with `mongo-driver`. `_db/mongodb` supplies `Open`,
which returns a `*data.Database` with `PingContext` and `Close` like
`*sql.DB`, and versioned Go migrations in the `migrations` package. The
`_orm/mongo-driver` stores keep role membership in `users.roleIds` and run
multi-document changes in transactions, which retry on write conflicts:
writing a document (`lock`) stands in for a row lock, so transaction
callbacks must be safe to run again.

sqlc keeps its SQL per database. `_orm/sqlc` holds
`scripts/check-sqlc.sh`, the README section and the stores whose Go is the
same on every database (`internal/data/account.go`, `audit.go`,
`token.go`); the Makefile adds the pinned `make sqlc` target and its
generate-check step when `.ORM` is `sqlc`. `_persistence/postgres-sqlc`
and `_persistence/mysql-sqlc` each supply `sqlc.yaml` (engine and type
overrides), the queries in `internal/data/queries`, the committed bindings
in `internal/data/sqlcdb`, the remaining stores mapping them to the biz
ports with the GORM stores' transaction boundaries, and
`internal/data/dialect.go` with the steps the shared stores call whose SQL
differs. A shared store compiles against each pairing's bindings, so its
queries keep one name and signature on every database. MySQL has no `RETURNING`, so its stores lock rows
first and then change them in the same transaction, and lists travel
through `sqlc.slice`. Another database adds `_persistence/<db>-sqlc` with
the same paths. After editing its queries,
run `make sqlc` in a generated project and copy `internal/data/sqlcdb` back.

The feature suite under `_base/tests` is shared by every pairing. Each
`_db` layer supplies `tests/support` with the same API: `StartDatabase`,
`LatestMigration` and `OpenState`, whose `State` reads and adjusts stored
records the suite cannot reach through public interfaces. For PostgreSQL and
MySQL, `_sql` holds `State` itself and the methods they share.
`_base/tests/support/server.go` serves every pairing: start a server with
`AnyPort` and read its addresses with `ServerLog.Addr`, because a port picked
beforehand can be taken before the server listens on it.
Keep SQL and driver calls out of the shared tests; add a `State` method for
every database instead, in `_sql` when both dialects accept its SQL. Scenarios exercise behavior through Make targets,
the built server, HTTP and gRPC, never through business, store or server
packages. `State` only prepares fixtures and faults (`RefuseGrant`,
`RefuseMail`, `BreakProfiles`), moves due times (`LoseHandoff`, `ExpireClaim`)
and reads what was stored. The mail suite shares one set of containers, so its
scenarios run in turn and undo every fault they inject. A behavior that needs changed sources, such as an operation
without a policy, belongs in `tests/installer`, which edits a generated
project and drives its server.
