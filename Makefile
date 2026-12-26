# Developer commands for the installer. Generated projects ship their own.

.DEFAULT_GOAL := test
PLAYGROUND ?= .playground
NAME ?= app

# answer passes --flag value for an installer answer given on the make
# command line, so environment variables such as CI=true are ignored.
answer = $(if $(filter command line,$(origin $(2))),--$(1)=$($(2)))

.PHONY: check tests-check test test-short test-gate test-projects test-web test-browser test-options test-smoke test-archives vet matrix playground
check:
	@files=$$(gofmt -l .) && { test -z "$$files" || { echo "$$files"; exit 1; }; }
	$(MAKE) tests-check
	go vet ./...
	go mod tidy -diff
	$(MAKE) test-short

# Rejects assertions that cannot fail, in the installer's tests and in the
# test sources of every layer, with the checker generated projects ship.
GO_TESTS := .
tests-check:
	go run templates/_base/scripts/check-tests.go $(GO_TESTS)

# -count=1 everywhere: the tests build the installer in another process, so
# go test does not notice a change to it and would repeat an earlier result.
test:
	go test -count=1 -timeout 40m ./...

test-short:
	go test -count=1 -short ./...

# The targets below are the jobs of the release gate, beside the full matrix.
# With KRATOS_CRAFT_GATE a test fails when this machine lacks a tool or port
# that it needs, where it would otherwise be skipped.
GATE_TEST := KRATOS_CRAFT_GATE=1 go test -count=1
SMOKE := TestProductionImage|TestWebImage|TestContainerDevelopment|TestContainerFullstack|TestLocalDevelopment
WEB := TestWebPackageBuilds|TestGeneratedWebTypes
# The slowest tests without a target of their own, about half of that time.
PROJECTS := TestPlayground|TestSuiteCommands|TestSQLCBindings|TestGeneratedBindings|TestTransportContract

# Every test that no other target runs, so a new test always has a job.
test-gate:
	$(GATE_TEST) -timeout 40m -skip '^($(SMOKE)|$(WEB)|$(PROJECTS)|TestBrowserSuite|TestOptionalProjects|TestRelease|TestApplicationMatrix)$$' ./...

# The commands and generated bindings of projects, run for real.
test-projects:
	$(GATE_TEST) -timeout 25m -run '^($(PROJECTS))$$' ./tests/installer

# The web package: install, checks, static build and generated types. Needs
# the Node.js and pnpm versions that it pins, but no Docker.
test-web:
	$(GATE_TEST) -timeout 20m -run '^($(WEB))$$' ./tests/installer

# The browser journeys of a generated project against its real API.
test-browser:
	$(GATE_TEST) -timeout 35m -run '^TestBrowserSuite$$' ./tests/installer

# make ci in projects that combine the optional choices. SHARD=index/count
# runs one part, as for the matrix.
test-options:
	KRATOS_CRAFT_MATRIX_SHARD=$(SHARD) $(GATE_TEST) -timeout 50m -run '^TestOptionalProjects$$' ./tests/installer

# Images and development environments. SMOKE=<test> runs one of them.
test-smoke:
	$(GATE_TEST) -timeout 30m -run '^($(SMOKE))$$' ./tests/installer

# Tag builds test the actual publication directory, manual gates build a
# temporary release.
test-archives:
	$(GATE_TEST) -timeout 20m -run '^TestRelease$$' ./tests/installer

vet:
	go vet ./...

# Generates, builds, regenerates and feature-tests application combos in
# Docker: MATRIX=pairwise for a local subset, MATRIX=full for the
# release gate over all 40. SHARD=index/count runs one part, for example
# make matrix MATRIX=full SHARD=0/10. A failure names the installer flags
# that reproduce it.
MATRIX ?= pairwise
matrix:
	KRATOS_CRAFT_MATRIX=$(MATRIX) KRATOS_CRAFT_MATRIX_SHARD=$(SHARD) \
		$(GATE_TEST) -timeout 6h -v -run '^TestApplicationMatrix$$' ./tests/installer

# Generates $(PLAYGROUND)/$(NAME) from the working tree, replacing an earlier
# one. TYPE, TRANSPORT, DB, ORM, PATTERN, LAYOUT, DEV_ENV, CI, UNIT_TESTS and
# GUIDE override the installer's defaults (a lone DB selects its default data
# access option), for example: make playground TYPE=fullstack DB=mysql LAYOUT=feature
# The project gets its own repository, because the web format check skips files
# that Git ignores, as this one does with $(PLAYGROUND).
playground:
	rm -rf "$(PLAYGROUND)/$(NAME)"
	go run ./cmd/kratos-craft "$(PLAYGROUND)/$(NAME)" --yes --no-git \
		$(call answer,type,TYPE) $(call answer,transport,TRANSPORT) $(call answer,db,DB) \
		$(call answer,orm,ORM) $(call answer,pattern,PATTERN) \
		$(call answer,layout,LAYOUT) $(call answer,dev-env,DEV_ENV) \
		$(call answer,ci,CI) $(call answer,unit-tests,UNIT_TESTS) \
		$(call answer,guide,GUIDE)
	git init --quiet "$(PLAYGROUND)/$(NAME)"
