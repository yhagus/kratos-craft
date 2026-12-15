# kratos-craft implementation plan

## Repository

Use one Go module at `github.com/yhagus/kratos-craft`. Keep the installer independent of the generated application's architecture.

| Path | Responsibility |
| --- | --- |
| `cmd/kratos-craft/main.go` | Thin executable entry point |
| `internal/cli`, `internal/wizard`, `internal/options` | Commands, prompts and validated selections |
| `internal/layer`, `internal/generate`, `internal/project` | Layer resolution, composition and project setup |
| `internal/matrix` | Valid combinations and pairwise selection |
| `templates/` | Embedded layers and embed.go |
| `tests/` | CLI, wizard, generation and installer scenarios with shared support |
| `.github/workflows/` | CI, matrix and release workflows |
| `scripts/`, `install.sh`, `Makefile` | Automation, installation and developer commands |
| `docs/`, `GLOSSARY.md`, `README.md`, `CHANGELOG.md`, `LICENSE` | Design, usage and release information |

## Delivery sequence

Start with HTTP and gRPC, PostgreSQL with GORM, Standard, layer-first, email verification and CSRF enabled, local Go and GitHub Actions. Each phase must leave a working, verified repository. Keep unavailable choices disabled until verified.

1. Build the installer, wizard and layer engine.
2. Generate a runnable reference application.
3. Implement identity, authorization and the API contract.
4. Complete infrastructure, workers, mail and observability.
5. Add the other database and persistence pairings.
6. Add CQRS, feature-first and HTTP-only variants.
7. Complete the release matrix, distribution and release process.

Use `make playground` for local inspection in the ignored `.playground/` directory. Support overrides such as `make playground DB=mysql ORM=sqlc LAYOUT=feature`.

## Verification

Follow [feature testing](adr/0017-test-through-public-entry-points.md) and [matrix coverage](adr/0018-separate-render-and-runtime-coverage.md). Exercise the wizard through a pseudoterminal. Check exit codes, output and generated files.

Generated projects expose `make test` and group scenarios under `tests/{auth,user,role,session,permission,mail,health,migration,startup}` with helpers in `tests/support`. Share scenarios across transports. Run the selected database, Redis and Mailpit through Testcontainers for Go. Use a single-node MongoDB replica set locally and in tests for transaction support.

Exercise email verification and CSRF as runtime settings. Smoke-test production images and containerized development for each of the five persistence pairings.

`go test ./...` renders all 240 combinations and checks that the pairwise subset covers every pair of application choices. `make matrix` runs the application matrix in Docker: generate, build, `make generate-check`, and the generated feature suites with coverage, failing when an operation is never reached over a selected transport. `MATRIX=pairwise` runs the subset that `.github/workflows/ci.yml` runs on pull requests and pushes to main. `MATRIX=full` runs all 40 combos with cold builds, as `.github/workflows/release-gate.yml` does before a release. `SHARD=index/count` splits either run.

## Releases

Offer GitHub Actions, GitLab CI/CD or no generated pipeline. Infer the provider from the remote when possible and default to GitHub Actions. Include formatting, linting, dependency security checks, tests, compilation and image builds.

Version the installer and templates together. Use major releases for breaking CLI or contract changes, minor releases for compatible features and patch releases for compatible fixes and dependency updates. Record the installer version in each generated README.

Release by adding the version's section to `CHANGELOG.md` and pushing tag `vX.Y.Z`. `.github/workflows/release.yml` checks the notes, runs `release-gate.yml` and the installer scenarios, builds the checksummed archives with `scripts/release.sh`, renders a project offline from the Linux archive and creates the GitHub release with that section as its notes. `tests/installer/release_test.go` builds the same archives, installs through `install.sh` from a local server, rejects a tampered archive and installs a tagged version with `go install` from a local module proxy.
