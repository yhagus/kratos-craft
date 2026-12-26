# kratos-craft

kratos-craft creates a standalone [Kratos](https://go-kratos.dev) service:
HTTP and optional gRPC, your choice of database and data access, pattern,
layout, development environment and CI. Choose Fullstack to add a separate
Nuxt web application. The generated project depends on nothing from
kratos-craft. See [docs/installer.md](docs/installer.md) for every option.

## Install

On macOS or Linux, the shell installer downloads the release archive for
your platform, verifies its SHA-256 against the release's `checksums.txt`,
installs `kratos-craft` into `~/.local/bin` and starts the wizard:

```sh
curl -fsSL https://raw.githubusercontent.com/yhagus/kratos-craft/main/install.sh | sh
```

Arguments after `sh -s --` go to `kratos-craft`, such as the project
directory or answers given as flags:

```sh
curl -fsSL https://raw.githubusercontent.com/yhagus/kratos-craft/main/install.sh | sh -s -- billing-api
```

Without a terminal (CI, containers) a bare run only installs;
`KRATOS_CRAFT_NO_WIZARD=1` does the same on a terminal.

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
To release, run `scripts/check-node.sh`, add the `## [X.Y.Z]` section to
CHANGELOG.md, run the release gate on that commit and push tag `vX.Y.Z`;
`.github/workflows/release.yml` publishes the archives.
`scripts/release.sh X.Y.Z dist` builds the same archives locally.

## License

MIT, see [LICENSE](LICENSE) and [NOTICE](NOTICE). Release archives include
the third-party notices of everything linked into the binary.
