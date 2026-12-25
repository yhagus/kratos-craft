# kratos-craft implementation plan

## Repository

Use one Go module at `github.com/yhagus/kratos-craft`. Keep the installer independent of the generated application's architecture.

| Path | Responsibility |
| --- | --- |
| `cmd/kratos-craft/main.go` | Thin executable entry point |
| `internal/cli`, `internal/wizard`, `internal/options` | Commands, prompts and validated selections |
| `internal/layer`, `internal/generate`, `internal/project` | Layer resolution, composition and project setup |
| `tests/installer/matrix_test.go` | Backend combos, render checks and pairwise selection |
| `templates/` | Embedded layers and embed.go |
| `tests/` | CLI, wizard, generation and installer scenarios with shared support |
| `.github/workflows/` | CI, matrix and release workflows |
| `scripts/`, `install.sh`, `Makefile` | Automation, installation and developer commands |
| `docs/`, `GLOSSARY.md`, `README.md`, `CHANGELOG.md`, `LICENSE` | Design, usage and release information |

## Original delivery sequence

Start with HTTP and gRPC, PostgreSQL with GORM, Standard, layer-first, email verification and CSRF enabled, local Go and GitHub Actions. Each phase must leave a working, verified repository. Keep unavailable choices disabled until verified.

1. Build the installer, wizard and layer engine.
2. Generate a runnable reference application.
3. Implement identity, authorization and the API contract.
4. Complete infrastructure, workers, mail and observability.
5. Add the other database and persistence pairings.
6. Add CQRS, feature-first and HTTP-only variants.
7. Complete the release matrix, distribution and release process.

Use `make playground` for local inspection in the ignored `.playground/` directory. Support overrides such as `make playground DB=mysql ORM=sqlc LAYOUT=feature`.

## Project setup implementation

The [approved design](project-setup.md) extends the existing installer. The following order keeps each change independently verifiable. Expose a choice in the wizard, flags and presets together once its files and setup steps work.

| Work | Acceptance check |
| --- | --- |
| Wizard and installer | Both wizard paths offer API only (default) and Fullstack. API only generates no `web/` files and works without Node.js. Fullstack generates `web/` even with `--no-install`. Equivalent flags and presets yield the same plan. Explicit overrides win and incompatible choices fail before writes. |
| Feature tests and optional units | Audit both suites against the [test boundaries](project-setup.md#feature-test-boundaries). Verify a broken public behavior fails the feature suite even with passing unit tests. Check that CI rejects a self-comparison and accepts an independent expectation. |
| Migration creation | Run the [migration safety scenarios](project-setup.md#migration-safety) for all five persistence pairings. Simulate a failed MongoDB registry update and check that no partial change remains. |
| HTTP contract and web types | Fix the OpenAPI generation inputs used by the backend. Compare actual responses with the contract, regenerate twice and check for a clean second run. A deliberate change to a generated type must fail the fullstack synchronization check. |
| Nuxt application and development | Verify local and Docker startup, isolated API and web commands, recovery with missing prerequisites, and offline rendering with `--no-install`. Exercise [browser journeys](project-setup.md#browser-feature-tests) from the static build as well as direct email links. |
| Project Guide | Render with a clean home directory. Check that `CLAUDE.md` contains only `@AGENTS.md`, that the guide uses the selected paths and commands, and that unrelated tooling is absent. With the guide disabled, preserve any existing instructions. |
| CI and release | Verify GitHub Actions, GitLab CI/CD and the local checks for projects without a pipeline. Keep [backend coverage](adr/0018-separate-render-and-runtime-coverage.md) and add the [optional combinations](adr/0021-test-optional-project-choices-separately.md). |

## Verification

Follow [feature testing](adr/0017-test-through-public-entry-points.md) and [matrix coverage](adr/0018-separate-render-and-runtime-coverage.md). Exercise the wizard through a pseudoterminal. Check exit codes, output and generated files.

`make check` rejects tautological assertions with `make tests-check`. Judge every other assertion with the [test review guide](test-review.md).

Generated projects expose `make test`, `make test-feature` and, with `--unit-tests`, `make test-unit`. They group feature scenarios under `tests/` with helpers in `tests/support`. Share scenarios across transports. Run the selected database, Redis and Mailpit through Testcontainers for Go. Use a single-node MongoDB replica set locally and in tests for transaction support.

Exercise email verification and CSRF as runtime settings. Smoke-test production images and containerized development for each of the five persistence pairings.

`go test ./...` renders all 240 combinations and checks that the pairwise subset covers every pair of application choices. `make matrix` runs the application matrix in Docker: generate, build, `make generate-check`, and the generated feature suites with coverage, failing when an operation is never reached over a selected transport. `MATRIX=pairwise` runs the subset that `.github/workflows/ci.yml` runs on pull requests and pushes to main. `MATRIX=full` runs all 40 combos with cold builds, as `.github/workflows/release-gate.yml` does before a release. `SHARD=index/count` splits either run.

## Releases

Offer GitHub Actions, GitLab CI/CD or no generated pipeline. Infer the provider from the remote when possible and default to GitHub Actions. Include formatting, linting, dependency security checks, tests, compilation and image builds.

Version the installer and templates together. Use major releases for breaking CLI or contract changes, minor releases for compatible features and patch releases for compatible fixes and dependency updates. Record the installer version in each generated README.

Before each release, run `scripts/check-node.sh`. It compares the Node.js version pinned in `templates/_type/fullstack/web` with the latest LTS patch on nodejs.org and fails when a newer one exists. Then update the web package as [Embedded layers](../templates/README.md#web-application) describes and, with the pinned Node.js and pnpm on `PATH`, run `go test -count=1 -v -run '^(TestWebPackageBuilds|TestGeneratedWebTypes|TestLocalDevelopment)$' ./tests/installer`. The first two tests, and the part of the third that starts both applications on ports 8000 and 3000, skip when those exact versions are missing or a port is taken, so check that they ran. The script is a manual step because it needs the network; `make check` and project generation do not.

Release by adding the version's section to `CHANGELOG.md` and pushing tag `vX.Y.Z`. `.github/workflows/release.yml` checks the notes, runs `release-gate.yml` and the installer scenarios, builds the checksummed archives with `scripts/release.sh`, renders a project offline from the Linux archive and creates the GitHub release with that section as its notes. `tests/installer/release_test.go` builds the same archives, installs through `install.sh` from a local server, rejects a tampered archive and installs a tagged version with `go install` from a local module proxy.
