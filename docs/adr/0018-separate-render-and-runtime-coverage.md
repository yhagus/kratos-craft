# Separate rendering coverage from runtime coverage

Commit c779701 (2026-12-17) reserved exhaustive coverage for releases and so replaced what this record says about pull requests. They render and vet the pairwise subset through `make check`. All 240 renders and the 40 runtime suites run before a release, and `make matrix` runs the pairwise runtime suites on demand.

Two transports, five database and access pairings, two patterns and two layouts yield 40 application combos. Two development modes and three CI choices bring rendering coverage to 240. Validate all renders on pull requests, run a pairwise application subset on pull requests and pushes to main, and require all 40 runtime suites before release. Pairwise coverage can miss failures involving three or more choices.
