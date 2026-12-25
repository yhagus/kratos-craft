# Developer commands for the installer. Generated projects ship their own.

.DEFAULT_GOAL := test
PLAYGROUND ?= .playground
NAME ?= app

# answer passes --flag value for an installer answer given on the make
# command line, so environment variables such as CI=true are ignored.
answer = $(if $(filter command line,$(origin $(2))),--$(1)=$($(2)))

.PHONY: check tests-check test test-short test-gate test-smoke test-archives vet matrix playground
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

test:
	go test -timeout 40m ./...

test-short:
	go test -short ./...

# Keep external Docker and archive checks fresh. Tag builds test the
# actual publication directory, manual gates build a temporary release.
test-gate:
	go test -timeout 40m -skip '^(TestProductionImage|TestContainerDevelopment|TestContainerFullstack|TestRelease|TestApplicationMatrix)$$' ./...

test-smoke:
	go test -count=1 -timeout 30m -run '^(TestProductionImage|TestContainerDevelopment|TestContainerFullstack)$$' ./tests/installer

test-archives:
	go test -count=1 -timeout 20m -run '^TestRelease$$' ./tests/installer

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
		go test -count=1 -timeout 6h -v -run '^TestApplicationMatrix$$' ./tests/installer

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
