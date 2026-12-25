# kratos-craft installer

This page describes the current installer. The [project setup design](project-setup.md) records the decisions behind its options.

Project creation is the default command. Cobra handles flags, help, version and the optional target directory. Huh handles terminal prompts. Keep the generation engine independent of both.

```sh
kratos-craft billing-api --module github.com/acme/billing-api --db postgres --orm gorm --transport both --pattern standard --layout layer --yes
```

## Input

Resolve explicit flags first, then a secret-free YAML preset supplied with `--config`, then interactive answers, then defaults. Skip answered questions and single-choice prompts. With `--yes`, use defaults for remaining questions. Reject incompatible selections.

A preset is one YAML mapping. Use creation flag names without the leading dashes. Use true or false for switches. Omit secrets, the destination and run controls such as `yes`, `force` and `dry-run`. For example, save the following as `team.yaml` and run `kratos-craft billing-api --config team.yaml --yes`. Pass `--no-git=false` to override the preset and enable Git setup.

```yaml
type: api
transport: both
db: postgres
orm: gorm
pattern: standard
layout: layer
dev-env: local
ci: github
unit-tests: false
guide: none
no-email-verification: false
no-csrf: false
no-install: true
no-git: true
```

`--type api` (the default, API only) creates the Go API. `--type fullstack` adds a separate Nuxt application in `web/` with its own pinned dependencies and lockfile. The API is the same for both types. Creating and building it never needs Node.js or pnpm, and its production image leaves `web/` out. In a Fullstack project, the root commands also cover `web/`: `make generate` writes the web client's API types, `make check` checks the web application, and the feature suite and `make ci` build it and test it in Chromium. They need the Node.js and pnpm versions `web/` pins and its installed dependencies. Both generated pipelines install these themselves.

Without `--ci` or a preset value, infer the pipeline from the target directory's `origin` remote: GitLab CI/CD when its host mentions gitlab, otherwise GitHub Actions. `--ci none` generates no pipeline.

Keep the directory, application name and Go module path distinct. Derive the application name from the directory. Suggest an editable module path from an available Git remote or use the directory name as a fallback.

The wizard asks for the target and module, then offers two paths. It skips that choice when only questions common to both are open.

- **Recommended settings** asks for the project type, database and Project Guide and uses defaults for everything else.
- **Customize everything** asks for the project type, transport, database with its access option, pattern, layout, development environment, CI provider, unit tests, Project Guide, email verification, CSRF, dependency installation and Git initialization.

`--unit-tests` adds unit test examples beside the business rules they exercise and a `make test-unit` command. Every project has the feature tests, with or without it.

`--guide claude-code` adds a Project Guide for Claude Code: `AGENTS.md` with the project's structure, commands and conventions, `CLAUDE.md` with the single line `@AGENTS.md`, the `go-implementer` agent for the Go backend and four skills in `.claude/skills/`. The text follows the selected project type, transport, database access, pattern, layout, development environment, CI provider and tests. It comes from the installer alone and never from your home directory. `--guide none` is the default: it adds no guidance and leaves existing `AGENTS.md`, `CLAUDE.md` and `.claude/` files as they are. When the guide would replace one of them, the usual overwrite confirmation applies.

Both paths show the resolved choices and the generation plan for confirmation before writing.

`--db` alone selects that database's default access option: GORM for PostgreSQL and MySQL, the official driver for MongoDB. **Customize everything** still offers the alternatives. With `--orm` alone, the wizard offers only the databases that option supports. Unattended runs keep PostgreSQL and reject an option that does not support it.

## Execution

- Resolve base, project type, transport, database, persistence, pattern, layout, CI, development, unit test and Project Guide layers into a [generation plan](adr/0015-compose-projects-from-embedded-layers.md).
- Print the plan and exit without writing on `--dry-run`. Support `--help` and `--version` independently of generation.
- Allow non-empty targets with `--force`. This flag alone does not authorize overwrites. Follow the [staging and merge policy](adr/0016-stage-generation-before-updating-the-target.md).
- Install dependencies and initialize Git by default, subject to `--no-install` and `--no-git`. Rendering itself requires no network access.
- Publish the source first, then download Go modules. For Fullstack with local development, also install the web dependencies in `web/` from the lockfile. That needs any release of the pinned Node.js major version and the exact pinned pnpm version. For Fullstack with Docker development, install nothing on the host: the containers install the dependencies on their first start, and the dry run and next steps say so. Starting development then needs Docker alone, without Go, Node.js or pnpm on the host.
- When a tool is missing or a download fails, run the remaining steps, keep the source and exit with an error. Report each failed step with the required versions, the recovery commands and their directory, then print the next steps.

## Distribution

Offer a shell installer, Go installation and direct GitHub Release downloads. Publish checksummed binaries for macOS, Linux and Windows on amd64 and arm64. The shell installer verifies the checksum before executing a downloaded binary.

`scripts/release.sh VERSION DIST` builds `kratos-craft_<os>_<arch>.tar.gz` (`.zip` on Windows) with the version stamped into `internal/cli.Version`, `LICENSE`, `NOTICE` and `THIRD_PARTY_NOTICES`, plus `checksums.txt`. Asset names carry no version, so `releases/latest/download/` serves the newest release. `install.sh` downloads the archive and checksums, rejects a mismatch before unpacking, and runs the installed binary with the arguments after `sh -s --`. Without arguments it starts the wizard only when a terminal is reachable and `KRATOS_CRAFT_NO_WIZARD` is not `1`; otherwise it only installs. `go install module@vX.Y.Z` reports that version from the module's build information. `.github/workflows/release.yml` publishes on a `vX.Y.Z` tag after `release-gate.yml` and the checks of the built archives pass, with the tag's CHANGELOG.md section as release notes.

## Ownership and secrets

Version 1 creates projects only. It provides no add-on or upgrade commands and requires no ongoing installer metadata. Include the MIT license for starter code and preserve third-party notices.

For a new local environment, generate independent JWT, outbox encryption, database and seed administrator secrets using cryptographically secure randomness. Keep them in a Git-ignored `.env`. Always preserve existing environment files. Commit only placeholders in `.env.example`. Never include secret values in a summary, dry run or log. The planned file set is reproducible while development credentials vary per installation.
