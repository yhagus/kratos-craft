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

## [0.4.0] - 2026-12-26

Each application of a generated project now has one Dockerfile, Fullstack projects get a production image for the web application, and Docker development uses a single `compose.yaml`. Nothing to do when upgrading: installing a newer release changes no existing project, and the CLI flags, wizard and presets are unchanged.

### Added

Fullstack web application
- `web/Dockerfile` builds a production image that serves the static build with nginx on port 8080 as a non-root user, without Node.js. `make web-image` builds it (`WEB_IMAGE=` sets the tag). The API address, `NUXT_PUBLIC_API_BASE_URL` (default `http://localhost:8000`), is fixed when the image is built, so each address needs an image of its own. A static host still works [d2742c7](https://github.com/yhagus/kratos-craft/commit/d2742c7849fa2a022dd5e0855f458736f9de94fb)
- The image's nginx leaves query strings and referrers out of its access log, so tokens from emailed links are not recorded there [d2742c7](https://github.com/yhagus/kratos-craft/commit/d2742c7849fa2a022dd5e0855f458736f9de94fb)
- `make ci` and the generated GitHub and GitLab pipelines of Fullstack projects also build the web image [d2742c7](https://github.com/yhagus/kratos-craft/commit/d2742c7849fa2a022dd5e0855f458736f9de94fb)

### Changed

Newly generated projects
- The root `Dockerfile` is the API's, and a Fullstack project has its web application's in `web/`. With `--dev-env docker`, the one `compose.yaml` starts the API, the dependencies and, in a Fullstack project, the web application, building the applications from a `dev` stage of their Dockerfiles. With `--dev-env local`, the default, `compose.yaml` still starts only the dependencies [d2742c7](https://github.com/yhagus/kratos-craft/commit/d2742c7849fa2a022dd5e0855f458736f9de94fb)
- In Docker development of a Fullstack project, run web commands with `docker compose exec web sh scripts/container.sh ...` instead of `docker compose exec web sh /app/scripts/web-container.sh ...`; the script is now `web/scripts/container.sh`. The Node.js version of the development container is set in `web/Dockerfile` [d2742c7](https://github.com/yhagus/kratos-craft/commit/d2742c7849fa2a022dd5e0855f458736f9de94fb)

### Removed

Newly generated projects
- `Dockerfile.dev`, `Dockerfile.web.dev` and `compose.override.yaml`, which Docker development used before [d2742c7](https://github.com/yhagus/kratos-craft/commit/d2742c7849fa2a022dd5e0855f458736f9de94fb)

### Fixed

Generated test suites
- Servers under test choose their own ports, so another program can no longer take a port picked beforehand. The helpers are in the new `tests/support/server.go`, and the Claude Code Project Guide's feature-testing skill says to use them [bd600f4](https://github.com/yhagus/kratos-craft/commit/bd600f42edc5bf137633356feb9067cf817be7f0) [a07b17e](https://github.com/yhagus/kratos-craft/commit/a07b17e6a61065e81cc726c5490db24fa8951189)
- MongoDB projects start the database again, up to three containers in all, when MongoDB finds its port taken [a96e6b8](https://github.com/yhagus/kratos-craft/commit/a96e6b83330920905d2bcb7d52570b3086afa8ee)

### Internal

- A tag publishes without running the release gate again when that exact commit already passed it [90dd96a](https://github.com/yhagus/kratos-craft/commit/90dd96acb699a52f7af9a7afba0f6b4316125480) [e73c77a](https://github.com/yhagus/kratos-craft/commit/e73c77a46e4d02f3c64e513dbe0f9a93b9138146); a warm Go cache and rebalanced jobs cut the gate from about 16 to 10 minutes [582e401](https://github.com/yhagus/kratos-craft/commit/582e401196636a8a3cfb9efa2de97418e8708a24); the gate tests the web image [c347df2](https://github.com/yhagus/kratos-craft/commit/c347df276aa16f297b4f7126e21a6a46a0447438); templates inside isolated directories are rendered [c247e4f](https://github.com/yhagus/kratos-craft/commit/c247e4fea49098ec2fe3cc36f0a3ad92ab50f82e); the one-Dockerfile decision is recorded [6bec7e2](https://github.com/yhagus/kratos-craft/commit/6bec7e28d4e337b3d1a100664c175b5c27823ea8)

## [0.3.0] - 2026-12-26

Choose an API only or a Fullstack project with a Nuxt web application, add unit tests and a Claude Code Project Guide, and create migrations with `make db-create`. Installing a newer release changes no existing project. **If you use GitLab CI/CD and generated a project with 0.2.0 or earlier, rename the `image:` job in its `.gitlab-ci.yml` by hand** (see Fixed).

### Added

Installer and wizard
- The wizard offers two paths. **Recommended settings** asks for the project type, database and Project Guide; **Customize everything** asks for every setting [67b47ed](https://github.com/yhagus/kratos-craft/commit/67b47ed0b84ad8d4963130291940e7c8fa7f44fe)
- `--type api` (the default, API only) or `--type fullstack`, which adds a standalone Nuxt application in `web/` with its own pinned dependencies and lockfile. The API is the same for both types [cb43648](https://github.com/yhagus/kratos-craft/commit/cb436483c38408ff50159896dad72d41933ba25a) [1087af0](https://github.com/yhagus/kratos-craft/commit/1087af0da347a96a0eddc36bad6c649bbe3cd3dc) [f7b9d52](https://github.com/yhagus/kratos-craft/commit/f7b9d52f613fb2db2538948f507f90b34dc7d616) [30abfe2](https://github.com/yhagus/kratos-craft/commit/30abfe29a897a9bdbe21f3df5508e411a1ebff99)
- `--unit-tests` (off by default) adds unit test examples beside the business rules and `make test-unit`. They supplement the feature tests, which every project has [9ccaddb](https://github.com/yhagus/kratos-craft/commit/9ccaddbe2aa853784e38ea41bc64a06523edc4a4) [7c2bb61](https://github.com/yhagus/kratos-craft/commit/7c2bb611ab968dcba60d7e6f9ce64771df180f3a)
- `--guide claude-code` adds a Project Guide tailored to the selected settings: `AGENTS.md`, a one-line `CLAUDE.md`, a `go-implementer` agent and four skills. The default, `none`, leaves existing guidance files alone [13bf0fe](https://github.com/yhagus/kratos-craft/commit/13bf0feff8275d455f2dbc873defbed3a30ee16f) [911dd69](https://github.com/yhagus/kratos-craft/commit/911dd69a3a8b1fee2d9bc28895c066e0455f971b)

Every generated project
- `make db-create NAME=...` writes the next migration without a database connection: a numbered Goose SQL file for PostgreSQL and MySQL, or a registered Go migration for MongoDB [d990986](https://github.com/yhagus/kratos-craft/commit/d990986f2438d95bf6f616121ff6cff57f77e933) [a647fae](https://github.com/yhagus/kratos-craft/commit/a647fae343b036515a479fdb8328cefc2e5440c0)
- `make test-feature` runs only the scenarios through public entry points. `make test` still runs every Go test, and `make test`, `make test-race` and `make cover` now fail when an enabled suite has no tests [3575a81](https://github.com/yhagus/kratos-craft/commit/3575a8164e4709a9047d5abc872165c082f2afa6) [7c2bb61](https://github.com/yhagus/kratos-craft/commit/7c2bb611ab968dcba60d7e6f9ce64771df180f3a)
- `make tests-check`, part of `make check`, rejects test assertions that cannot fail [b595a6d](https://github.com/yhagus/kratos-craft/commit/b595a6dffe4250028508c5a658833dbfa08cb293)

Fullstack web application
- A client-rendered Nuxt application with sign-in and a protected dashboard with the user's profile and sign-out [5d2d16d](https://github.com/yhagus/kratos-craft/commit/5d2d16d8ce2304b6781337eceb5a0cc879addc51) [c5648ee](https://github.com/yhagus/kratos-craft/commit/c5648eeab9924a389c5d2660ac3db6c220579c96)
- Registration and email verification, including confirming a new account while another account is signed in [8e52fc5](https://github.com/yhagus/kratos-craft/commit/8e52fc53efee5811e056c2e80625aff7f0d18f4c) [5d6c46f](https://github.com/yhagus/kratos-craft/commit/5d6c46f2dc34dc14e285a8ba2b04ed0f4aad4b8e)
- Password recovery through the emailed link [095eb48](https://github.com/yhagus/kratos-craft/commit/095eb487cacef677e389f7a437b8acb0fea710ae)
- Sessions survive reloads and are coordinated across tabs. The access token stays in memory. Outside HTTPS and `localhost`, two tabs refreshing at once can end the session [7ca8db1](https://github.com/yhagus/kratos-craft/commit/7ca8db1c67a34fba4a37c836711116232e1bbbfc)
- A shared API client typed from the OpenAPI document. The types are committed; `make generate` writes them and `make generate-check` fails when they are out of date [fc2a28d](https://github.com/yhagus/kratos-craft/commit/fc2a28dc0451358fe28ec14b557f2f7f0f1e83e8) [e152233](https://github.com/yhagus/kratos-craft/commit/e15223343223fb9caf10772360d9975a1a2056a5) [7437f22](https://github.com/yhagus/kratos-craft/commit/7437f2287c2f301c5046b71193eb1350be465eb4)
- `make dev` starts both applications, `make dev-api` and `make dev-web` one of them, on the host or in Docker (API on port 8000, web on 3000). With Docker development the installer installs nothing on the host [c031506](https://github.com/yhagus/kratos-craft/commit/c031506c1cc732fa9aec2300cfd750677811530a) [f3455d0](https://github.com/yhagus/kratos-craft/commit/f3455d006ffcbf97fb52f0c60edcdf37278df27d) [5d8aaae](https://github.com/yhagus/kratos-craft/commit/5d8aaae977a1c24d81e7e80a761bfe221fc1474c) [ef662b6](https://github.com/yhagus/kratos-craft/commit/ef662b64308520e44950fd870300b2ba5749fff9)
- `make check`, `make ci` and both generated pipelines check and build `web/`, and the feature suite tests it in Chromium against the real API. A killed browser test run stops every program it started [c474e04](https://github.com/yhagus/kratos-craft/commit/c474e04d85689847075d679b1f23a2ce374ae370) [e6d4d62](https://github.com/yhagus/kratos-craft/commit/e6d4d6279b314b1a451f6e736a1fb61e876f97db)
- The copied shadcn-vue components ship with their license [4e48f24](https://github.com/yhagus/kratos-craft/commit/4e48f24673a0c54b4f3c061741610f4d69e608f5)

### Changed

Requirements
- Local development of a Fullstack project needs Node.js 26.x and exactly pnpm 12.30.1 on the host. Docker development needs neither to run the applications, but `make generate`, `make check`, `make ci` and the browser tests still need both on the host [c031506](https://github.com/yhagus/kratos-craft/commit/c031506c1cc732fa9aec2300cfd750677811530a) [5d8aaae](https://github.com/yhagus/kratos-craft/commit/5d8aaae977a1c24d81e7e80a761bfe221fc1474c)

Installer and wizard
- The wizard now asks you to choose a path before the other settings, so scripted terminal input written for 0.2.0 needs updating [67b47ed](https://github.com/yhagus/kratos-craft/commit/67b47ed0b84ad8d4963130291940e7c8fa7f44fe)
- The wizard no longer skips the database question whenever `--db` or `--orm` is given: Customize everything asks for the access option after `--db` alone when that database has more than one, and `--orm` alone limits the databases offered. Unattended runs are unchanged [67b47ed](https://github.com/yhagus/kratos-craft/commit/67b47ed0b84ad8d4963130291940e7c8fa7f44fe)
- When a setup tool is missing or a download fails, the installer runs the remaining steps, reports each failure with its recovery command and directory, and exits with an error. The source stays complete [c031506](https://github.com/yhagus/kratos-craft/commit/c031506c1cc732fa9aec2300cfd750677811530a)

Newly generated projects
- A migration section with no SQL is refused, also in hand-written migrations; write `SELECT 1;` when there is nothing to do. One unfinished migration stops all pending ones, and `make db-rollback` refuses an unfinished down operation. The message says what is missing [d990986](https://github.com/yhagus/kratos-craft/commit/d990986f2438d95bf6f616121ff6cff57f77e933) [a647fae](https://github.com/yhagus/kratos-craft/commit/a647fae343b036515a479fdb8328cefc2e5440c0) [86ba3c6](https://github.com/yhagus/kratos-craft/commit/86ba3c6fb9982d684260ef3750be059f68dc7644)
- An unknown `migrate` command prints usage and exits 2 [d990986](https://github.com/yhagus/kratos-craft/commit/d990986f2438d95bf6f616121ff6cff57f77e933) [a647fae](https://github.com/yhagus/kratos-craft/commit/a647fae343b036515a479fdb8328cefc2e5440c0)

### Removed

- Generated projects no longer have `Store.WithOutboxTransaction`, which only tests used [2359ce4](https://github.com/yhagus/kratos-craft/commit/2359ce45a9981ccfa64d23db1067501916d7fad8)

### Fixed

- gitlab.com rejected the whole generated pipeline because of a job named `image`, a reserved key. The job is now `production-image`. **Projects generated with 0.2.0 or earlier must rename the `image:` job in `.gitlab-ci.yml` by hand**, for example to `production-image` [9f7b6e0](https://github.com/yhagus/kratos-craft/commit/9f7b6e0515f847ff22048f5ec1e012084c151fad)
- `make cover` no longer fails on GitLab's Docker-in-Docker runners, where the containers run on another host [d4c6805](https://github.com/yhagus/kratos-craft/commit/d4c6805c5698d82fb4b4980a1193eb553fd758d5)
- The OpenAPI document now matches the running API: statuses, empty bodies, bare arrays, required and nullable fields, cookies and one error envelope. The API itself behaves as before, so regenerate any client built from the old document [b06dc53](https://github.com/yhagus/kratos-craft/commit/b06dc53d85495e84e4ef237c4d35e0dff8b6a3da)
- The README of CQRS feature-first projects no longer names a type that does not exist [2d8c747](https://github.com/yhagus/kratos-craft/commit/2d8c747f29fc294b252d0a51b77f8defcbf7c126)
- Mail and observability tests in generated projects are more reliable on loaded machines [00ecf9a](https://github.com/yhagus/kratos-craft/commit/00ecf9afe708471ea7432c4e9b07833e94e2176f) [0543155](https://github.com/yhagus/kratos-craft/commit/054315555ee7c8bad7dfbf86e00e6e0f5af33247)

### Internal

- Tests of the installer, generated projects and web application [64308dd](https://github.com/yhagus/kratos-craft/commit/64308dd39733a9f84fa977821120343165584c24) [9e85c91](https://github.com/yhagus/kratos-craft/commit/9e85c918d6a0428d9eab94fabb4f8ba5bea25c03) [6118937](https://github.com/yhagus/kratos-craft/commit/6118937b1ec05c8c9f8f1ec1f601c2837d56700f) [ab3cb8c](https://github.com/yhagus/kratos-craft/commit/ab3cb8c8bae8dfd879a7dfc2fb92915e537b73b8) [da886a0](https://github.com/yhagus/kratos-craft/commit/da886a075e88c3fa6f665537f400c4d84e44fa13) [e46a693](https://github.com/yhagus/kratos-craft/commit/e46a693507834615442328a931b8e10a1fee01d2) [abb2070](https://github.com/yhagus/kratos-craft/commit/abb20701a676d3a84ddea72bbd1a948cf00d5a0a) [7a0440d](https://github.com/yhagus/kratos-craft/commit/7a0440d43a23c1281e752a520fd0b1c328a3c285) [c3804e8](https://github.com/yhagus/kratos-craft/commit/c3804e85a1ae8e258975a2c1e248f022946dcebb) [05edc9b](https://github.com/yhagus/kratos-craft/commit/05edc9b32d61b4072548380729d461a95bba4c8a) [627cfed](https://github.com/yhagus/kratos-craft/commit/627cfed2b231847c526280c11d4b32b04669cb65) [2b55f82](https://github.com/yhagus/kratos-craft/commit/2b55f82ac167ebe7fbf315fcd55de2288e0f39ad) [41379a9](https://github.com/yhagus/kratos-craft/commit/41379a97f884f125a006fe5c22d578e7de7cf290) [80a2585](https://github.com/yhagus/kratos-craft/commit/80a2585a2400120ce6032b03b3d3861c1136cec2) [bf6e975](https://github.com/yhagus/kratos-craft/commit/bf6e975917098be0de56f30631de4868db3fbd71) [baaab76](https://github.com/yhagus/kratos-craft/commit/baaab762b06169e7eaf633bafd5d6466e4970840) [da29acd](https://github.com/yhagus/kratos-craft/commit/da29acd596ad8b432bd98fd9f8e5b1bc6ccc8273) [715f3df](https://github.com/yhagus/kratos-craft/commit/715f3df14644cacd4b16430fd6b0c08e47e2d810) [9310571](https://github.com/yhagus/kratos-craft/commit/9310571f62f2bfb553a4f1f767e98a0061f9fe16) [5af0229](https://github.com/yhagus/kratos-craft/commit/5af0229032eb240fc65ce6f25f088d08d57f1583) [796353c](https://github.com/yhagus/kratos-craft/commit/796353c7f3b72e59106e0e1b9cde72bb0c3098b8) [6ea8391](https://github.com/yhagus/kratos-craft/commit/6ea8391513ed3227d9c5c879234c35eb53a67437) [f0583b5](https://github.com/yhagus/kratos-craft/commit/f0583b5c119fda8de70eafd39f1de9bc886989b3) [72c91c6](https://github.com/yhagus/kratos-craft/commit/72c91c6831cd4b843bad4c5d5235b7ced616696b) [4a9b3e2](https://github.com/yhagus/kratos-craft/commit/4a9b3e2ede69dd87cd08859eeec8908695c414a6) [f080807](https://github.com/yhagus/kratos-craft/commit/f080807d07eba5cc05d8d919bda54146216fcbe3) [02d102d](https://github.com/yhagus/kratos-craft/commit/02d102d7a675f1b871962faf57ae5983731262de) [aebffa1](https://github.com/yhagus/kratos-craft/commit/aebffa1011f05fd42bccc65cd00944fcdd7ee374) [18cb92f](https://github.com/yhagus/kratos-craft/commit/18cb92f672a55f6e2193ec00d40a94bf15bac3f2)
- Design, reference and generated-project documentation [0f13d03](https://github.com/yhagus/kratos-craft/commit/0f13d030940bfa2c6f77af2c93bbd05a4e8f81c8) [b16af15](https://github.com/yhagus/kratos-craft/commit/b16af1583cb7f8dbacd2bda1060d90dc4a2a8450) [3254d90](https://github.com/yhagus/kratos-craft/commit/3254d9014a257f23563dd19f9f28b9c3fed85c1c) [fd73350](https://github.com/yhagus/kratos-craft/commit/fd73350b5124b753698a6738906b6f4157e773a5) [c8aa51d](https://github.com/yhagus/kratos-craft/commit/c8aa51d75fb93a617650a6ba88c8d6f9f7ade76d) [8187cbb](https://github.com/yhagus/kratos-craft/commit/8187cbb4a9fe7a8f349bce8db614a756add2bcaa) [a2a5767](https://github.com/yhagus/kratos-craft/commit/a2a5767ecc8e8dbc2badeb718d525069cc65f132) [9ca65ba](https://github.com/yhagus/kratos-craft/commit/9ca65ba8495e65317bee5b5be755cc4f8388864f) [4c2fb44](https://github.com/yhagus/kratos-craft/commit/4c2fb44e0a1a648af82c73cfb473268912c628e0) [bdb3b9f](https://github.com/yhagus/kratos-craft/commit/bdb3b9f8f1c1b39c9e30fbbc0391ae209eba5a66) [5577714](https://github.com/yhagus/kratos-craft/commit/55777143bcfa8a96f29d58cfe04e373a7d0cda14) [6d41817](https://github.com/yhagus/kratos-craft/commit/6d41817d471d74ceb8b63db260d1b374edf5a150) [df1d82a](https://github.com/yhagus/kratos-craft/commit/df1d82a32dff2534dfc34ae89a573a524640f8e8) [0f518bd](https://github.com/yhagus/kratos-craft/commit/0f518bddf11bbf724f154b0e57b1dacf421c2100) [6f5fa5b](https://github.com/yhagus/kratos-craft/commit/6f5fa5b0240368529652a699b56329872da1fb50) [7a19c02](https://github.com/yhagus/kratos-craft/commit/7a19c0272f46b9dd512f0f874fb85f1af59ba271) [12cbf41](https://github.com/yhagus/kratos-craft/commit/12cbf4187ee9461d6d21e32d94ecd12b2a4db589) [c4e77c9](https://github.com/yhagus/kratos-craft/commit/c4e77c9fb8c13926e46f06bb59b3d7a4fd805568) [da2daaf](https://github.com/yhagus/kratos-craft/commit/da2daaf5e5a5c4357158033fcfe405780eb28cf2) [796dcdf](https://github.com/yhagus/kratos-craft/commit/796dcdfd6872f55a9d21fdda6992a74fbedb6e80) [6a38ea7](https://github.com/yhagus/kratos-craft/commit/6a38ea7cb09ccf12739c72f756c4d753e9ade310) [1f5d1d7](https://github.com/yhagus/kratos-craft/commit/1f5d1d70156dcc2f525000c222572b95a3f83180) [f4f17c4](https://github.com/yhagus/kratos-craft/commit/f4f17c49aa19c79111bd710e116481b0fdad61cf) [cfc3dcb](https://github.com/yhagus/kratos-craft/commit/cfc3dcb8943363ea61f4f936ab08bca3b7d2dc74) [21c3c74](https://github.com/yhagus/kratos-craft/commit/21c3c74f4cec27c84fc814e7b002b8e0f5133a7f) [d7cf95a](https://github.com/yhagus/kratos-craft/commit/d7cf95ac50e937c75d35e66faf9c51df30e1a911)
- Release checks: the pinned Node.js is compared with the latest LTS, and a release now requires the web, browser and Docker Fullstack tests [9f24e15](https://github.com/yhagus/kratos-craft/commit/9f24e159ce303c0b901e4dcb06f309c7f8961ee5) [8c1895b](https://github.com/yhagus/kratos-craft/commit/8c1895be3dc47ca6bf106dea50c6798fffe35029) [34a1bc8](https://github.com/yhagus/kratos-craft/commit/34a1bc87803b6b12d4db871d5fd9a18e8a664d68)
- Refactoring with no change in behavior [ee65763](https://github.com/yhagus/kratos-craft/commit/ee65763969398ccf34be2cb8960c8f0ec5e76023) [355ab09](https://github.com/yhagus/kratos-craft/commit/355ab095c95205bd1e21a1ca33141ff999cb2c4a) [812db32](https://github.com/yhagus/kratos-craft/commit/812db329a27617854d5793b7edd25996845c7b41) [06602f7](https://github.com/yhagus/kratos-craft/commit/06602f7d00735c1cd9aaad8a29cdcb29b72f379b) [11ef4c2](https://github.com/yhagus/kratos-craft/commit/11ef4c2094971ee8cccc2201459f2be79856cc4e)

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
