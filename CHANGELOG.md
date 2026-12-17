# Changelog

Notable changes to kratos-craft, the installer and the templates it embeds,
which share one [semantic version](https://semver.org/spec/v2.0.0.html):

- major for breaking CLI or generated-contract changes,
- minor for compatible features,
- patch for compatible fixes and dependency updates.

Each release has a `## [X.Y.Z] - YYYY-MM-DD` section, grouped under
Added, Changed, Deprecated, Removed, Fixed and Security as in
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Pushing tag
`vX.Y.Z` publishes that section as the GitHub release notes; the release
fails when it is missing or empty (`scripts/release-notes.sh X.Y.Z`).

## [Unreleased]

## [0.2.0] - 2026-12-18

The installer now starts the wizard on a bare install, and the wizard suggests `kratos-api` as the project directory.

### Added

Installer and wizard
- `curl -fsSL https://raw.githubusercontent.com/yhagus/kratos-craft/main/install.sh | sh` with no arguments installs kratos-craft and then starts the wizard, like create-nest-kit, when a terminal is reachable. Without a terminal (CI, containers) it only installs. Set `KRATOS_CRAFT_NO_WIZARD=1` to skip the wizard on a bare run [c00bc49](https://github.com/yhagus/kratos-craft/commit/c00bc49e4e514c9c3164eb9bd3a7dbbeac1848a8)

### Changed

Installer and wizard
- The wizard's "Project directory" prompt now defaults to `kratos-api` instead of `.`, so a bare install run from `$HOME` no longer generates into it. Interactive `kratos-craft` with no directory argument now suggests `kratos-api`; unattended runs (`--yes`) are unchanged [584431d](https://github.com/yhagus/kratos-craft/commit/584431d64fbea4f90e66250e1f6e4d8d440a8ad4)

Internal (CI only, no user-visible effect)
- Installer checks are streamlined and exhaustive coverage is reserved for releases [c779701](https://github.com/yhagus/kratos-craft/commit/c7797018bce88b6f2dc35101a46ea09408b6ed84)

## [0.1.0] - 2026-12-17

First release. kratos-craft creates a standalone Kratos v3 service from an installer; the generated project depends on nothing from kratos-craft.

### Added

Installer and wizard
- Generate a standalone Kratos v3 service from the `kratos-craft` installer [f584e98](https://github.com/yhagus/kratos-craft/commit/f584e98c2ba0e8e5ee5f7c01e32c3f4ed1486898)
- Unattended runs resolve settings from explicit flags and strict YAML presets [8ae0d1e](https://github.com/yhagus/kratos-craft/commit/8ae0d1e118932abe8a5d7580b719c94f95a0af6e)
- Interactive Huh wizard guides project creation, with option labels kept next to the options and one shared chooser [e358f38](https://github.com/yhagus/kratos-craft/commit/e358f382dae2b9d769c2ea16bf7184ae01ce5150) [681a406](https://github.com/yhagus/kratos-craft/commit/681a406f09edc239a5a0d25bf26453c6a429b9b3)
- Embedded layers resolve offline, and the installer previews generated files and setup steps before writing [48d20f7](https://github.com/yhagus/kratos-craft/commit/48d20f715aa1c09215bf038500ab1105789bc94a)
- Projects are staged and validated first, merges are preflighted and failed writes roll back [81fd146](https://github.com/yhagus/kratos-craft/commit/81fd146418c974887871b853823432f89f77d350)
- Generated service settings are validated, slog is configured and transport shutdown is bounded [9531850](https://github.com/yhagus/kratos-craft/commit/95318509e907de29a09e14eeece15bf7975d61da)
- Generated projects get private local credentials and finish their own setup [a92cde8](https://github.com/yhagus/kratos-craft/commit/a92cde8dd1049c00a4ab38b118ed65907f92dd81)
- Swagger title and API version are set at generation time [779b049](https://github.com/yhagus/kratos-craft/commit/779b049678d71f72877f6e5340d17b0103d65e07)
- Interactive wizard prompts no longer lose input or hang on Linux, because a finished prompt stops reading the terminal (bubbletea upgrade) [6c47902](https://github.com/yhagus/kratos-craft/commit/6c479020a99247cb5eba8720396ac82d35ceefab)

Stack choices
- PostgreSQL with sqlc or GORM, Goose migrations and transactional writes [abaf5dd](https://github.com/yhagus/kratos-craft/commit/abaf5dd27ea35bb5b379ec6ac67e3647d32754f5) [c065600](https://github.com/yhagus/kratos-craft/commit/c06560088a2330331dc7de1a302d747925800c37)
- MySQL with GORM or sqlc, sharing one feature suite across databases [8c881df](https://github.com/yhagus/kratos-craft/commit/8c881dfc7fd76cb613d9b763f1f364b7d726f04d) [6471408](https://github.com/yhagus/kratos-craft/commit/6471408ac265baa4447decbd684d3cadb3fd52a5)
- MongoDB with transactional persistence [4c16d1a](https://github.com/yhagus/kratos-craft/commit/4c16d1ab45518149f823f6953d183312c82c6533)
- HTTP-only applications without a gRPC server [b90ba57](https://github.com/yhagus/kratos-craft/commit/b90ba57e008ca72d2569a7b73eafe94b15fba98f)
- Opt-in Redis caching and dependency-aware readiness probes [5a992ff](https://github.com/yhagus/kratos-craft/commit/5a992ff94e2c48b3cd37211c07f84e96a46620b7)
- CQRS pattern with separate command and query handlers [83a9af4](https://github.com/yhagus/kratos-craft/commit/83a9af4768047696bf345ed02dedb917e2dad1df)
- Feature-first layout (user, role, auth and platform packages) as an alternative to layer-first [4581dbc](https://github.com/yhagus/kratos-craft/commit/4581dbcfa54eb4976b924cadda1fdab08722eb18) [458bd2c](https://github.com/yhagus/kratos-craft/commit/458bd2c957510e219b7cf057c66cdc2de04fbc58)
- Generated developer commands, playground and CI [95bebcf](https://github.com/yhagus/kratos-craft/commit/95bebcfa524278af642fcf796607e1ee9c021ce4)

Generated project features (same behavior over HTTP and gRPC)
- Shared health endpoints with reproducible bindings and Swagger UI [b0c38d9](https://github.com/yhagus/kratos-craft/commit/b0c38d91383695b7ba733a87f04724a09840df8b)
- Request validation and consistent HTTP and gRPC failure mapping [6dcf622](https://github.com/yhagus/kratos-craft/commit/6dcf6228964bf0daa3603e815383f8d596b05aa3)
- Verified administrators and system grants seeded atomically [3358ea2](https://github.com/yhagus/kratos-craft/commit/3358ea23e07718288ea6f25eddc2849fa5e3cb1a)
- Login, profile access and session revocation [48b7730](https://github.com/yhagus/kratos-craft/commit/48b77303caef5e7138dc38a058a522a6cb63b90e)
- Atomic refresh-token rotation and personal session management [49fe8d1](https://github.com/yhagus/kratos-craft/commit/49fe8d1000d06868da15e8fdfb84388766343206)
- Role management with permissions enforced on current grants [1931b29](https://github.com/yhagus/kratos-craft/commit/1931b291193b4f17e8d0aeb230b5e45796dfa08c)
- User, profile and administrative session management [80a71ce](https://github.com/yhagus/kratos-craft/commit/80a71cec6cdd66f2c8b19a23f1ce76ebc9f89612)
- Browser request protection and abuse throttling [3874082](https://github.com/yhagus/kratos-craft/commit/3874082d3a57d7253d389e092474390133d5ffa9)
- Durable outbox events dispatched to background workers [2a6f66b](https://github.com/yhagus/kratos-craft/commit/2a6f66bcefd8c11c69f2897da1822d8a2197f555)
- Transactional email over SMTP [92404e1](https://github.com/yhagus/kratos-craft/commit/92404e11db816b517f5abde81c05f3f60f9d59c5)
- Account registration and email ownership verification [447cad4](https://github.com/yhagus/kratos-craft/commit/447cad457d14b2c179971e5cae3c48af30365f54)
- Password recovery and change [c04027d](https://github.com/yhagus/kratos-craft/commit/c04027dd41f8d81423953df8ab480ae8aa67b48d)
- Request and background-delivery observability [f33e8e0](https://github.com/yhagus/kratos-craft/commit/f33e8e0c11250c3d8540df1bd6a812c30fc58892)
- Audit of security-sensitive operations without collecting credentials, correlated through the request telemetry context [67d0d07](https://github.com/yhagus/kratos-craft/commit/67d0d07c6df9ce3bf015354f05a1323be0a95dd3) [a8aa8f6](https://github.com/yhagus/kratos-craft/commit/a8aa8f6f24a11137440ebea8da121a23406383dc)
- Local development and production containers [3b80616](https://github.com/yhagus/kratos-craft/commit/3b80616ee9ccc11e3d72998f2d6404444fa93a9a)
- `REQUEST_TIMEOUT` (default 10s) bounds every HTTP and gRPC request in generated projects, replacing Kratos' implicit 1s, and the throttle's Redis call budget is a quarter of it instead of a fixed 250ms, so password endpoints no longer fail with 500 or 503 under load ([#37](https://github.com/yhagus/kratos-craft/issues/37)) [215d6a8](https://github.com/yhagus/kratos-craft/commit/215d6a881ce23c56084a70cba279e4e7d0984da8)

Distribution
- Checksummed cross-platform release archives (macOS, Linux, Windows; amd64, arm64) and a `curl | sh` installer that verifies SHA-256 [9119fec](https://github.com/yhagus/kratos-craft/commit/9119fec66d3664a648c9caf438bc80e5d7971458)
- Full rendering and application matrix verified before release [76c6722](https://github.com/yhagus/kratos-craft/commit/76c6722b6ec958dc6f00999abfb41ddf4c89ab03)

### Changed

- Generated projects refuse development defaults in production and document every setting [e27bb93](https://github.com/yhagus/kratos-craft/commit/e27bb9327fb253dbe3840e493a24e86cd0501584)
- Plaintext database connections are allowed over loopback [d6ddf6a](https://github.com/yhagus/kratos-craft/commit/d6ddf6a6588eddb8dfcbebc48c2ac34da7af5be5)
- Internal errors are logged, and ports and use cases are named consistently [3805568](https://github.com/yhagus/kratos-craft/commit/3805568c9bac8aa5531e15b242bb9a1eb87743e5) [b13ef7e](https://github.com/yhagus/kratos-craft/commit/b13ef7ea379049696195e862ce97bbc0e9d5e028)
- go-redis internal logs go through slog [a880c0b](https://github.com/yhagus/kratos-craft/commit/a880c0bcd8546937e98f0ba837786e729d5db6bc)
- The installer is built with Go 1.26.12 [15c2438](https://github.com/yhagus/kratos-craft/commit/15c2438c5557e947ec70d8287165152457d989b6) [e27bb93](https://github.com/yhagus/kratos-craft/commit/e27bb9327fb253dbe3840e493a24e86cd0501584)

### Fixed

- Account locking order prevents password-reset deadlocks [f7e599c](https://github.com/yhagus/kratos-craft/commit/f7e599c887896fc1e40c18fe993527d5eecb1ba0)
- Generated MongoDB projects stop retrying store transactions once their context is cancelled, so with the database down the outbox worker no longer outlives the 15s stop timeout and the process exits cleanly on shutdown instead of with status 1 [477c102](https://github.com/yhagus/kratos-craft/commit/477c102eedfc8d7b58c6de88e8b08162b7a57145)
- Mail link and retry backoff tests stabilized in generated projects [d63e52f](https://github.com/yhagus/kratos-craft/commit/d63e52f67840d47c3ab9bfcfedd1b93f6f0ee66c)

### Internal

- Baseline of the existing design and license [985d58a](https://github.com/yhagus/kratos-craft/commit/985d58a91c74f332b584de7e354bcec3424d0c9f); CI remote host parsing clarified [349e810](https://github.com/yhagus/kratos-craft/commit/349e810a3ba39661a56969cdbb4a286367ba610c); feature suite runs after parallel renders with a wider wizard deadline, CQRS suites run one at a time and the transport contract fixture passes the request timeout [dc6d55d](https://github.com/yhagus/kratos-craft/commit/dc6d55d66062df6ba90381371c95a93a5dd4875c) [bd06c0a](https://github.com/yhagus/kratos-craft/commit/bd06c0abdf1aae72e8e3a7efd428fdd24cc1ee93) [90ddd7f](https://github.com/yhagus/kratos-craft/commit/90ddd7fc86f367ae352ba2a1927c5f70426769f1); a 503-on-deadline change was added and reverted before release [da0f31c](https://github.com/yhagus/kratos-craft/commit/da0f31c12b14042249a1fe153216ca59067ec5b0) [4a6023a](https://github.com/yhagus/kratos-craft/commit/4a6023adcd9f82d6afafc81d7b50f6dbb6e8601f)
