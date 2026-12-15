# Embedded layers

Keep shared Standard, layer-first Go files under `_base` with imports rooted at
`example.com/starter`. To update common dependencies, copy the generated
project's tidy go.mod back to `_base/go.mod.tmpl` with that module name and
keep its checksums in `_base/go.sum`. Every project uses this checksum set.
Include sums for optional requirements there too.

Selected directories under `_transport`, `_db`, `_orm`, `_persistence`, `_pattern`,
`_layout`, `_dev` and `_ci` add files relative to their root. For example,
`_transport/both/internal/server/grpc.go` contributes `internal/server/grpc.go`.
Each destination must have one owner. Put alternatives in mutually exclusive
layers. Keep incomplete options disabled in options.Settings.Validate.

A layer may also supply a manifest.yaml. A layout layer relocates shared
packages with rules, never file lists, as `_layout/feature` does:

```yaml
relocate:
  internal/biz: {dir: internal/user, package: user, rename: {UserRepo: Repository}}
  internal/data: {dir: internal/user/data}
```

A rule moves every file of that package, from any selected layer, and the
packages nested in it (`internal/data/sqlcdb` goes to
`internal/user/data/sqlcdb`, keeping its name). `package` renames the moved
package itself and defaults to the base name of `dir`. `rename` renames its
package-level identifiers, at their declarations and at every qualified use.
Rendering rewrites import paths and qualifiers (`biz.UserRepo` becomes
`user.Repository`). Where a file or its package already declares the new
package name, as a `user` data model does, the import keeps the original name
as its alias. Comments, documentation and configuration follow too: whole-path
mentions of a relocated directory move (`internal/data/queries` in
`sqlc.yaml`) and qualified identifiers take the new name. Write shared files so
these rules suffice: refer to relocated directories by their whole relative
path, or through a variable as `scripts/check-sqlc.sh` does, and keep the
original package name equal to its directory name.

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

Conflicting contributions fail before publication. Keep manifests secret-free.

## Layouts

`_layout/layer` keeps the shared sources as written, with Kratos names such
as `biz.UserRepo` and `biz.UserUsecase`. Every business port is named
`<Name>Repo` and every use case `<Name>Usecase` (`biz.RoleRepo`,
`biz.AuthUsecase`), and `data.Store` implements every port. `_layout/feature`
relocates `internal/biz` to the `internal/user` feature package, renaming the
user ones to `user.Repository` and `user.Usecase`, with `data` and `service`
subpackages beneath it. A type rename in the shared sources needs the matching
rename rule in `_layout/feature`. Each layout adds its README section. A new
package that belongs to the feature needs a rule in `_layout/feature`; a new
file in a relocated package needs nothing.

## Patterns

`_pattern/standard` and `_pattern/cqrs` each supply the user and role
operations: in the business package `user_usecase.go` and `role_usecase.go`
(Standard) or `*_command.go` and `*_query.go` handlers (CQRS),
`internal/service/user.go` and `role.go` (`UserService`, `RoleService` and
`AuthService.UpdateProfile`), `cmd/server/services.go` (`newUserServices`),
`tests/migration/pattern_test.go` (`createRole`) and the README section.
Both build on the shared `_base/internal/biz/user.go` and `role.go`, which
keep the repository and transaction contracts and the write steps
(`newUser`, `insertRole`, `updateRole`, `deleteRole`) so persistence
behaves the same. Query handlers take the read-only `UserReader` and
`RoleReader` subsets. A feature-first rename for a pattern identifier goes
in `_layout/feature`; it must not collide with any identifier, field names
included, in the relocated package.

## Transports

`_transport/both` and `_transport/http` each supply `internal/server/transports.go`
(`NewTransports`), `internal/conf/transport.go` (listen addresses) and
`tests/migration/transport_test.go` (`rpcEnabled`). Only `both` ships
`internal/server/grpc.go` and its request observer `observe_grpc.go`; both keep the Protobuf, HTTP and gRPC bindings. To
add a service, add a field to `server.Services`, construct it in
`cmd/server/main.go`, register it in `NewHTTPServer` and `NewGRPCServer`, and
gate gRPC-only test steps on `rpcEnabled`.

## Pipelines and developer commands

`_base/Makefile.tmpl` pins goimports, golangci-lint and govulncheck and
defines the checks every project shares; `make check` and `make ci` group
them. `_ci/github` and `_ci/gitlab` ship a pipeline that only runs those
Make targets, plus the README `ci` section; `_ci/none` ships the section
alone. Keep checks in the Makefile so `make ci` reproduces any pipeline,
and keep the pipelines' Go version (`1.26.x`, `golang:1.26`) on the minor
version of `_base/go.mod.tmpl`. Templates pass `make lint` (`_base/.golangci.yml`)
and `make imports-check`, which keeps the project's own imports in a
last group: write `example.com/starter` imports after third-party ones.
`tests/installer/pipeline_test.go` checks that every `make` step a pipeline
runs exists.

## Development environments

`_dev/local` and `_dev/docker` each supply the `dev` Make target. Docker mode
also ships `Dockerfile.dev` and `compose.override.yaml`, which runs the
application with Air using the `container` addresses. Every project gets the
production `Dockerfile`, which builds all of `cmd/` and copies `configs/` and
`migrations/` when present, without Air. `README.md.tmpl` and
`quickStart` in `internal/cli/root.go` keep the per-mode commands in step.
When a persistence pairing becomes selectable, add it to `persistence` in
`tests/installer/image_test.go` to smoke-test its image and container
development.

## Persistence

`_db/<db>` owns what every access option shares for one database: `Open`
in `internal/data`, `cmd/migrate`, Goose migrations, Compose service and
settings. `_orm/<orm>` owns the stores and keeps their SQL portable across
databases. `_persistence/<db>-<orm>` holds what one pairing alone needs,
such as GORM's dialect in `internal/data/dialect.go`. List a pairing in
`options.Pairings` (with a wizard label) once its suite passes. A database
with a single access option gets it when `--db` is selected alone.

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
`LatestMigration`, `OpenStore` and `OpenState`, whose `State` reads and
adjusts stored records the suite cannot reach through public interfaces.
Keep SQL and driver calls out of the shared tests; add a `State` method to
every `_db` layer instead.
