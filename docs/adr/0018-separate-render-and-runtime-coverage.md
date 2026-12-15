# Separate rendering coverage from runtime coverage

Two transports, five database and access pairings, two patterns and two layouts yield 40 application combos. Two development modes and three CI choices bring rendering coverage to 240. Validate all renders on pull requests, run a pairwise application subset on pull requests and pushes to main, and require all 40 runtime suites before release. Pairwise coverage can miss failures involving three or more choices.
