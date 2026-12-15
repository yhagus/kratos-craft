# kratos-craft

kratos-craft creates a standalone [Kratos](https://go-kratos.dev) service:
HTTP and optional gRPC, your choice of database and data access, pattern,
layout, development environment and CI. The generated project depends on
nothing from kratos-craft. See [docs/installer.md](docs/installer.md) for
every option.

## Install

On macOS or Linux, the shell installer downloads the release archive for
your platform, verifies its SHA-256 against the release's `checksums.txt`
and installs `kratos-craft` into `~/.local/bin`:

```sh
curl -fsSL https://raw.githubusercontent.com/yhagus/kratos-craft/main/install.sh | sh
```

Pass arguments after `sh -s --` to create a project right away; the wizard
prompts on your terminal:

```sh
curl -fsSL https://raw.githubusercontent.com/yhagus/kratos-craft/main/install.sh | sh -s -- billing-api
```

`KRATOS_CRAFT_VERSION=1.2.3` installs a given release and
`KRATOS_CRAFT_INSTALL_DIR` changes the target directory.

With Go installed:

```sh
go install github.com/yhagus/kratos-craft/cmd/kratos-craft@latest
```

Each [GitHub release](https://github.com/yhagus/kratos-craft/releases)
also offers archives for macOS, Linux and Windows on amd64 and arm64, with
`checksums.txt` to verify them (`sha256sum --check --ignore-missing
checksums.txt`).

## Versions

The installer and its embedded templates share one semantic version, which
`kratos-craft --version` prints and each generated README records. Changes
are listed in [CHANGELOG.md](CHANGELOG.md).

## Development

`make test` runs the installer scenarios and all renders; see
[docs/implementation.md](docs/implementation.md) for the release matrix.
To release, add the `## [X.Y.Z]` section to CHANGELOG.md and push tag
`vX.Y.Z`; `.github/workflows/release.yml` publishes the archives once the
release gate passes. `scripts/release.sh X.Y.Z dist` builds the same
archives locally.

## License

MIT, see [LICENSE](LICENSE) and [NOTICE](NOTICE). Release archives include
the third-party notices of everything linked into the binary.
