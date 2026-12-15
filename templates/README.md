# Embedded layers

Keep shared Standard, layer-first Go files under `_base` with imports rooted at
`example.com/starter`. To update common dependencies, copy the generated
project's tidy go.mod back to `_base/go.mod.tmpl` with that module name and
keep its checksums in `_base/go.sum`. Every project uses this checksum set.
Include sums for optional requirements there too.

Selected directories under `_transport`, `_db`, `_orm`, `_pair`, `_pattern`,
`_layout`, `_dev` and `_ci` add files relative to their root. For example,
`_transport/both/internal/server/grpc.go` contributes `internal/server/grpc.go`.
Each destination must have one owner. Put alternatives in mutually exclusive
layers. Keep incomplete options disabled in options.Settings.Validate.

A layer may also supply a manifest.yaml. For example, a layout layer could use

```yaml
relocate:
  internal/biz: {dir: internal/user, package: user}
```

Relocation moves files directly in that package, updates package declarations
and rewrites imports. Match the original package name to its directory name
when using implicit imports. Use explicit import aliases otherwise.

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

## Persistence pairings

`_db/<db>` owns the database: connection (`data.Open`), Goose migrations,
the `migrate` command and the feature suite. `_orm/<orm>` holds what an
access option shares across databases, and `_pair/<db>-<orm>` what depends
on both. Each pairing supplies `data.NewStore(*sql.DB)`, `data.NewUserRepo`
and the biz ports listed in `cmd/server/main.go`, with the same transaction
boundaries. For sqlc, `_orm/sqlc` adds `scripts/check-sqlc.sh` and the
README section; the Makefile adds the pinned `make sqlc` target and its
generate-check step when `.ORM` is `sqlc`. `_pair/postgres-sqlc` supplies
`sqlc.yaml` (engine and type overrides), the queries in
`internal/data/queries`, the committed bindings in `internal/data/sqlcdb`
and the stores mapping them. Another database adds `_pair/<db>-sqlc` with
the same paths. After editing its queries, regenerate the bindings with
`sqlc generate` in a generated project and copy `internal/data/sqlcdb` back.

## Transports

`_transport/both` and `_transport/http` each supply `internal/server/transports.go`
(`NewTransports`), `internal/conf/transport.go` (listen addresses) and
`tests/migration/transport_test.go` (`rpcEnabled`). Only `both` ships
`internal/server/grpc.go`; both keep the Protobuf, HTTP and gRPC bindings. To
add a service, add a field to `server.Services`, construct it in
`cmd/server/main.go`, register it in `NewHTTPServer` and `NewGRPCServer`, and
gate gRPC-only test steps on `rpcEnabled`.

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
